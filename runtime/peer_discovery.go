package per

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	cid "github.com/ipfs/go-cid"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/peerstore"
	"github.com/libp2p/go-libp2p/core/routing"
	"github.com/libp2p/go-libp2p/p2p/discovery/mdns"
	multiaddr "github.com/multiformats/go-multiaddr"
)

// PeerDiscovery combines LAN discovery (mDNS) with explicitly configured
// peers. It implements ContentRouting only as a compatibility adapter for
// PER's block/entity exchange: every known peer is a candidate provider, and
// the block protocol decides whether that peer actually has the requested CID.
// It does not implement a DHT or claim global provider-record publication.
type discoveredPeer struct {
	info      peer.AddrInfo
	expiresAt time.Time
}

type PeerDiscovery struct {
	host        host.Host
	mu          sync.RWMutex
	peers       map[peer.ID]discoveredPeer
	mdns        mdns.Service
	mdnsEnabled bool
	closed      bool
	done        chan struct{}
	closeMu     sync.Once
	closeErr    error
	updates     chan struct{}
	cursor      uint64
}

type peerDiscoveryNotifee struct {
	discovery *PeerDiscovery
}

func (n peerDiscoveryNotifee) HandlePeerFound(info peer.AddrInfo) {
	_ = n.discovery.addPeer(info, peerstore.TempAddrTTL)
}

const (
	perMDNSServiceName  = "_prismatec-per._udp"
	peerDiscoveryWindow = 2 * time.Second
)

// NewPeerDiscovery starts native mDNS discovery for PER nodes on the same LAN.
// The service is owned by the returned PeerDiscovery and is stopped by Close.
func NewPeerDiscovery(h host.Host) (*PeerDiscovery, error) {
	if h == nil {
		return nil, ErrInvalidConfig
	}
	d := &PeerDiscovery{
		host: h, peers: make(map[peer.ID]discoveredPeer),
		updates: make(chan struct{}), done: make(chan struct{}), mdnsEnabled: true,
	}
	service := mdns.NewMdnsService(h, perMDNSServiceName, peerDiscoveryNotifee{discovery: d})
	if err := service.Start(); err != nil {
		return nil, fmt.Errorf("per: start LAN peer discovery: %w", err)
	}
	d.mdns = service
	return d, nil
}

// NewStaticPeerDiscovery creates a discovery table without multicast. It is
// intended for Internet deployments using configured peer multiaddresses,
// private overlays, VPNs, or operator-managed relay addresses.
func NewStaticPeerDiscovery(h host.Host, peers ...peer.AddrInfo) (*PeerDiscovery, error) {
	if h == nil {
		return nil, ErrInvalidConfig
	}
	d := &PeerDiscovery{
		host: h, peers: make(map[peer.ID]discoveredPeer),
		updates: make(chan struct{}), done: make(chan struct{}),
	}
	for _, info := range peers {
		if err := d.AddPeer(info); err != nil {
			return nil, err
		}
	}
	return d, nil
}

// AddPeer registers a peer and its dialable multiaddresses. Addresses are
// retained in the libp2p peerstore so normal host.Connect can establish the
// authenticated transport connection when a transfer is attempted.
func (d *PeerDiscovery) AddPeer(info peer.AddrInfo) error {
	return d.addPeer(info, peerstore.PermanentAddrTTL)
}

func (d *PeerDiscovery) addPeer(info peer.AddrInfo, ttl time.Duration) error {
	if d == nil || d.host == nil || info.ID == "" || info.ID == d.host.ID() || len(info.Addrs) == 0 {
		return ErrInvalidConfig
	}
	copyInfo := peer.AddrInfo{ID: info.ID, Addrs: append([]multiaddr.Multiaddr(nil), info.Addrs...)}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return fmt.Errorf("per: peer discovery is closed")
	}
	d.host.Peerstore().AddAddrs(info.ID, info.Addrs, ttl)
	expiresAt := time.Time{}
	if ttl != peerstore.PermanentAddrTTL {
		expiresAt = time.Now().Add(ttl)
	}
	d.peers[info.ID] = discoveredPeer{info: copyInfo, expiresAt: expiresAt}
	close(d.updates)
	d.updates = make(chan struct{})
	return nil
}

// snapshot returns peers and the current generation channel under one write
// lock, preventing an update from being lost between snapshot and wait.
func (d *PeerDiscovery) snapshot() ([]peer.AddrInfo, <-chan struct{}, <-chan struct{}) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	expired := false
	for id, entry := range d.peers {
		if !entry.expiresAt.IsZero() && !now.Before(entry.expiresAt) {
			delete(d.peers, id)
			expired = true
		}
	}
	if expired {
		close(d.updates)
		d.updates = make(chan struct{})
	}
	ids := make([]peer.ID, 0, len(d.peers))
	for id := range d.peers {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	peers := make([]peer.AddrInfo, 0, len(ids))
	for _, id := range ids {
		info := d.peers[id].info
		peers = append(peers, peer.AddrInfo{
			ID: info.ID, Addrs: append([]multiaddr.Multiaddr(nil), info.Addrs...),
		})
	}
	return peers, d.updates, d.done
}

// Peers returns a stable snapshot of currently known peer addresses.
func (d *PeerDiscovery) Peers() []peer.AddrInfo {
	if d == nil {
		return nil
	}
	peers, _, _ := d.snapshot()
	return peers
}

// Provide validates the CID but deliberately performs no global publication.
// Peers are discovered independently through mDNS or configured addresses.
func (d *PeerDiscovery) Provide(ctx context.Context, key cid.Cid, _ bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if d == nil || !key.Defined() {
		return ErrInvalidConfig
	}
	return nil
}

// FindProvidersAsync collects candidates for a bounded discovery window, then
// streams the complete candidate set. Delivery is deliberately not bounded by
// the discovery timer: a slow block/manifest probe must not lose later peers.
// Callers that stop reading early must cancel ctx to release the sender.
func (d *PeerDiscovery) FindProvidersAsync(ctx context.Context, key cid.Cid, count int) <-chan peer.AddrInfo {
	// A zero (or negative) count means all currently discoverable peers.
	// Keep the channel bounded; consumers that stop early cancel their context.
	limit := count
	if limit < 0 {
		limit = 0
	}
	out := make(chan peer.AddrInfo, 64)
	if d == nil || !key.Defined() {
		close(out)
		return out
	}

	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		close(out)
		return out
	}
	startOffset := d.cursor
	d.cursor++
	d.mu.Unlock()

	go func() {
		defer close(out)
		waitForLANPeers := d.mdnsEnabled
		timer := time.NewTimer(peerDiscoveryWindow)
		timerC := timer.C
		defer timer.Stop()
		seen := make(map[peer.ID]struct{})
		candidates := make([]peer.AddrInfo, 0)

		for {
			peers, updates, done := d.snapshot()
			if len(peers) == 0 {
				// An initially empty static table may still receive peers via
				// AddPeer while a lookup is active; keep the discovery window open.
				waitForLANPeers = true
			}
			if len(peers) > 0 {
				start := int(startOffset % uint64(len(peers)))
				peers = append(peers[start:], peers[:start]...)
			}
			for _, info := range peers {
				if _, exists := seen[info.ID]; exists {
					continue
				}
				seen[info.ID] = struct{}{}
				candidates = append(candidates, info)
				if limit > 0 && len(candidates) >= limit {
					break
				}
			}
			if (limit > 0 && len(candidates) >= limit) || !waitForLANPeers {
				break
			}

			select {
			case <-ctx.Done():
				return
			case <-done:
				return
			case <-timerC:
				goto deliver
			case <-updates:
				// Generation channels broadcast each update to every lookup.
			}
		}

	deliver:
		for _, info := range candidates {
			select {
			case <-ctx.Done():
				return
			case out <- info:
			}
		}
	}()
	return out
}

// Assert the adapter remains compatible with the exchange's routing port.
var _ routing.ContentRouting = (*PeerDiscovery)(nil)

// Close stops mDNS. Static discovery has no background service to stop.
func (d *PeerDiscovery) Close() error {
	if d == nil {
		return nil
	}
	d.closeMu.Do(func() {
		d.mu.Lock()
		d.closed = true
		close(d.done)
		d.mu.Unlock()
		if d.mdns != nil {
			d.closeErr = d.mdns.Close()
		}
	})
	return d.closeErr
}
