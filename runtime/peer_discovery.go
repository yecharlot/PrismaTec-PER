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
	multiaddr "github.com/multiformats/go-multiaddr"
	"github.com/libp2p/go-libp2p/p2p/discovery/mdns"
)

// PeerDiscovery combines LAN discovery (mDNS) with explicitly configured
// peers. It implements ContentRouting only as a compatibility adapter for
// PER's block/entity exchange: every known peer is a candidate provider, and
// the block protocol decides whether that peer actually has the requested CID.
// It does not implement a DHT or claim global provider-record publication.
type PeerDiscovery struct {
	host     host.Host
	mu       sync.RWMutex
	peers    map[peer.ID]peer.AddrInfo
	mdns     mdns.Service
	closeMu  sync.Once
	closeErr error
	updates  chan struct{}
	cursor   uint64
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
	d := &PeerDiscovery{host: h, peers: make(map[peer.ID]peer.AddrInfo), updates: make(chan struct{})}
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
	d := &PeerDiscovery{host: h, peers: make(map[peer.ID]peer.AddrInfo), updates: make(chan struct{}, 1)}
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
	d.host.Peerstore().AddAddrs(info.ID, info.Addrs, ttl)
	copyInfo := peer.AddrInfo{ID: info.ID, Addrs: append([]multiaddr.Multiaddr(nil), info.Addrs...)}
	d.mu.Lock()
	d.peers[info.ID] = copyInfo
	close(d.updates)
	d.updates = make(chan struct{})
	d.mu.Unlock()
	return nil
}

// Peers returns a stable snapshot of currently known peer addresses.
func (d *PeerDiscovery) Peers() []peer.AddrInfo {
	if d == nil {
		return nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	ids := make([]peer.ID, 0, len(d.peers))
	for id := range d.peers {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := make([]peer.AddrInfo, 0, len(ids))
	for _, id := range ids {
		info := d.peers[id]
		out = append(out, peer.AddrInfo{ID: info.ID, Addrs: append([]multiaddr.Multiaddr(nil), info.Addrs...)})
	}
	return out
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

// FindProvidersAsync returns known peers as candidate providers. The receiving
// block protocol verifies availability and CID integrity before accepting data.
func (d *PeerDiscovery) FindProvidersAsync(ctx context.Context, key cid.Cid, count int) <-chan peer.AddrInfo {
	out := make(chan peer.AddrInfo)
	if d == nil || !key.Defined() {
		close(out)
		return out
	}

	d.mu.Lock()
	startOffset := d.cursor
	d.cursor++
	d.mu.Unlock()

	go func() {
		defer close(out)
		timer := time.NewTimer(peerDiscoveryWindow)
		defer timer.Stop()
		seen := make(map[peer.ID]struct{})
		candidates := make([]peer.AddrInfo, 0)
		for {
			peers := d.Peers()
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
				if count > 0 && len(candidates) >= count {
					break
				}
			}
			if count > 0 && len(candidates) >= count {
				break
			}

			d.mu.RLock()
			updates := d.updates
			d.mu.RUnlock()
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				goto deliver
			case <-updates:
				// A generation channel is closed on every peer-table update.
				// All concurrent lookups wake and take a fresh snapshot.
			}
		}

	deliver:
		// Discovery collection ends at the deadline, but candidate delivery
		// has no discovery timer: slow manifest/block probes must still be
		// able to consume every candidate collected during the window.
		for _, info := range candidates {
			select {
			case <-ctx.Done():
				return
			case out <- info:
			}
		}
	}()
	return out
}ackage per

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
	multiaddr "github.com/multiformats/go-multiaddr"
	"github.com/libp2p/go-libp2p/p2p/discovery/mdns"
)

// PeerDiscovery combines LAN discovery (mDNS) with explicitly configured
// peers. It implements ContentRouting only as a compatibility adapter for
// PER's block/entity exchange: every known peer is a candidate provider, and
// the block protocol decides whether that peer actually has the requested CID.
// It does not implement a DHT or claim global provider-record publication.
type PeerDiscovery struct {
	host     host.Host
	mu       sync.RWMutex
	peers    map[peer.ID]peer.AddrInfo
	mdns     mdns.Service
	closeMu  sync.Once
	closeErr error
	updates  chan struct{}
	cursor   uint64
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
	d := &PeerDiscovery{host: h, peers: make(map[peer.ID]peer.AddrInfo), updates: make(chan struct{})}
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
	d := &PeerDiscovery{host: h, peers: make(map[peer.ID]peer.AddrInfo), updates: make(chan struct{}, 1)}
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
	d.host.Peerstore().AddAddrs(info.ID, info.Addrs, ttl)
	copyInfo := peer.AddrInfo{ID: info.ID, Addrs: append([]multiaddr.Multiaddr(nil), info.Addrs...)}
	d.mu.Lock()
	d.peers[info.ID] = copyInfo
	close(d.updates)
	d.updates = make(chan struct{})
	d.mu.Unlock()
	return nil
}

// Peers returns a stable snapshot of currently known peer addresses.
func (d *PeerDiscovery) Peers() []peer.AddrInfo {
	if d == nil {
		return nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	ids := make([]peer.ID, 0, len(d.peers))
	for id := range d.peers {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := make([]peer.AddrInfo, 0, len(ids))
	for _, id := range ids {
		info := d.peers[id]
		out = append(out, peer.AddrInfo{ID: info.ID, Addrs: append([]multiaddr.Multiaddr(nil), info.Addrs...)})
	}
	return out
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

// FindProvidersAsync returns known peers as candidate providers. The receiving
// block protocol verifies availability and CID integrity before accepting data.
func (d *PeerDiscovery) FindProvidersAsync(ctx context.Context, key cid.Cid, count int) <-chan peer.AddrInfo {
	out := make(chan peer.AddrInfo)
	if d == nil || !key.Defined() {
		close(out)
		return out
	}
	startOffset := uint64(0)
	if known := d.Peers(); len(known) > 0 {
		startOffset = d.cursor.Add(1) - 1
	}
	go func() {
		defer close(out)
		timer := time.NewTimer(peerDiscoveryWindow)
		defer timer.Stop()
		seen := make(map[peer.ID]struct{})
		for {
			peers := d.Peers()
			if len(peers) > 0 {
				start := int(startOffset % uint64(len(peers)))
				peers = append(peers[start:], peers[:start]...)
			}
			for _, info := range peers {
				if _, exists := seen[info.ID]; exists {
					continue
				}
				if count > 0 && len(seen) >= count {
					return
				}
				select {
				case <-ctx.Done():
					return
				case out <- info:
					seen[info.ID] = struct{}{}
				}
			}
			if count > 0 && len(seen) >= count {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				return
			case <-d.updates:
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
		if d.mdns != nil {
			d.closeErr = d.mdns.Close()
		}
	})
	return d.closeErr
}
