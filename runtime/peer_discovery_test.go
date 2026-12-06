package per

import (
	"context"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestPeerDiscoveryTransfersEntityWithoutDHT(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	providerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil { t.Fatal(err) }
	defer providerHost.Close()
	consumerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil { t.Fatal(err) }
	defer consumerHost.Close()

	providerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	defer providerStore.Close()
	consumerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	defer consumerStore.Close()

	entity, err := NewEntity(ipfsConfig(providerStore))
	if err != nil { t.Fatal(err) }
	for i := uint64(0); i < 2; i++ {
		value := string(rune('1' + i))
		_, err := entity.RequestTransition(ctx, TransitionRequest{
			ID: "native-discovery-" + value, ActorID: "owner", Capability: "write", ExpectedVersion: i,
			Operation: testOperation(func(state *MutableState) error {
				state.Set("counter", value)
				return nil
			}),
		})
		if err != nil { t.Fatal(err) }
	}

	providerDiscovery, err := NewStaticPeerDiscovery(providerHost)
	if err != nil { t.Fatal(err) }
	defer providerDiscovery.Close()
	consumerDiscovery, err := NewStaticPeerDiscovery(consumerHost, peer.AddrInfo{
		ID: providerHost.ID(),
		Addrs: providerHost.Addrs(),
	})
	if err != nil { t.Fatal(err) }
	defer consumerDiscovery.Close()

	providerSync, err := NewEntitySync(providerStore, providerHost, providerDiscovery)
	if err != nil { t.Fatal(err) }
	policy, err := NewPeerIDAllowlist(providerHost.ID())
	if err != nil { t.Fatal(err) }
	consumerSync, err := NewEntitySyncWithCustodyAuthorizer(consumerStore, consumerHost, consumerDiscovery, policy)
	if err != nil { t.Fatal(err) }

	if err := providerSync.ProvideEntity(ctx, entity.Identity().RootCID); err != nil {
		t.Fatal(err)
	}
	manifest, err := consumerSync.SyncEntity(ctx, entity.Identity().RootCID)
	if err != nil { t.Fatal(err) }
	if manifest.Version != 2 {
		t.Fatalf("recovered version=%d, want 2", manifest.Version)
	}
	records, err := consumerStore.LoadRecords(ctx, entity.Identity().RootCID)
	if err != nil { t.Fatal(err) }
	if len(records) != 2 {
		t.Fatalf("recovered records=%d, want 2", len(records))
	}
	if records[len(records)-1].Snapshot.Version != 2 {
		t.Fatalf("last record version=%d, want 2", records[len(records)-1].Snapshot.Version)
	}
}

func TestPeerDiscoveryRejectsInvalidAndSelfPeers(t *testing.T) {
	h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil { t.Fatal(err) }
	defer h.Close()

	discovery, err := NewStaticPeerDiscovery(h)
	if err != nil { t.Fatal(err) }
	defer discovery.Close()

	if err := discovery.AddPeer(peer.AddrInfo{}); err == nil {
		t.Fatal("expected empty peer to be rejected")
	}
	if err := discovery.AddPeer(peer.AddrInfo{ID: h.ID(), Addrs: h.Addrs()}); err == nil {
		t.Fatal("expected self peer to be rejected")
	}
	if got := len(discovery.Peers()); got != 0 {
		t.Fatalf("known peers=%d, want 0", got)
	}
}

func TestPeerDiscoveryStreamsPeersAddedDuringLookup(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	localHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil { t.Fatal(err) }
	defer localHost.Close()
	remoteHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil { t.Fatal(err) }
	defer remoteHost.Close()

	discovery, err := NewStaticPeerDiscovery(localHost)
	if err != nil { t.Fatal(err) }
	defer discovery.Close()
	keyString, err := ContentCID([]byte("discovery-window-test"))
	if err != nil { t.Fatal(err) }
	key, err := decodeRawCID(keyString)
	if err != nil { t.Fatal(err) }

	providers := discovery.FindProvidersAsync(ctx, key, 10)
	time.Sleep(25 * time.Millisecond)
	if err := discovery.AddPeer(peer.AddrInfo{ID: remoteHost.ID(), Addrs: remoteHost.Addrs()}); err != nil {
		t.Fatal(err)
	}
	select {
	case provider, ok := <-providers:
		if !ok {
			t.Fatal("provider stream closed before the newly discovered peer arrived")
		}
		if provider.ID != remoteHost.ID() {
			t.Fatalf("provider=%s, want %s", provider.ID, remoteHost.ID())
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for newly discovered peer")
	}
}

func TestPeerDiscoveryFindsLANPeerWhenMDNSSupported(t *testing.T) {
	firstHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/0.0.0.0/tcp/0"))
	if err != nil { t.Fatal(err) }
	defer firstHost.Close()
	secondHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/0.0.0.0/tcp/0"))
	if err != nil { t.Fatal(err) }
	defer secondHost.Close()

	first, err := NewPeerDiscovery(firstHost)
	if err != nil { t.Skipf("mDNS unavailable in this environment: %v", err) }
	defer first.Close()
	second, err := NewPeerDiscovery(secondHost)
	if err != nil { t.Skipf("mDNS unavailable in this environment: %v", err) }
	defer second.Close()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, info := range first.Peers() {
			if info.ID == secondHost.ID() {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Skip("mDNS multicast discovery is unavailable in this test environment")
}

func TestPeerDiscoveryRotatesCandidateWindow(t *testing.T) {
	localHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil { t.Fatal(err) }
	defer localHost.Close()
	discovery, err := NewStaticPeerDiscovery(localHost)
	if err != nil { t.Fatal(err) }
	defer discovery.Close()

	remotes := make([]*peer.AddrInfo, 0, 3)
	hosts := make([]interface{ Close() error }, 0, 3)
	for i := 0; i < 3; i++ {
		h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
		if err != nil { t.Fatal(err) }
		hosts = append(hosts, h)
		info := peer.AddrInfo{ID: h.ID(), Addrs: h.Addrs()}
		remotes = append(remotes, &info)
		if err := discovery.AddPeer(info); err != nil { t.Fatal(err) }
	}
	defer func() {
		for _, h := range hosts { _ = h.Close() }
	}()

	keyString, err := ContentCID([]byte("candidate-rotation-test"))
	if err != nil { t.Fatal(err) }
	key, err := decodeRawCID(keyString)
	if err != nil { t.Fatal(err) }

	collect := func() map[peer.ID]struct{} {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		found := make(map[peer.ID]struct{})
		for info := range discovery.FindProvidersAsync(ctx, key, 2) {
			found[info.ID] = struct{}{}
		}
		return found
	}
	first := collect()
	second := collect()
	union := make(map[peer.ID]struct{})
	for id := range first { union[id] = struct{}{} }
	for id := range second { union[id] = struct{}{} }
	if len(first) != 2 || len(second) != 2 {
		t.Fatalf("candidate windows sizes = %d and %d, want 2 and 2", len(first), len(second))
	}
	if len(union) != 3 {
		t.Fatalf("candidate windows reached %d distinct peers, want all 3", len(union))
	}
}
