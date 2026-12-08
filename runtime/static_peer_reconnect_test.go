package per

import (
	"context"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
)

// TestStaticPeerReconnectResumesEntitySynchronization verifies that a peer
// retained through explicit multiaddresses can be dialed again after a
// transport disconnect and can extend, rather than replace, local history.
func TestStaticPeerReconnectResumesEntitySynchronization(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	providerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer providerHost.Close()

	consumerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumerHost.Close()

	providerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer providerStore.Close()

	consumerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer consumerStore.Close()

	entity, err := NewEntity(ipfsConfig(providerStore))
	if err != nil {
		t.Fatal(err)
	}
	transition := func(id, value string, version uint64) {
		t.Helper()
		_, transitionErr := entity.RequestTransition(ctx, TransitionRequest{
			ID: id, ActorID: "owner", Capability: "write", ExpectedVersion: version,
			Operation: testOperation(func(state *MutableState) error {
				state.Set("counter", value)
				return nil
			}),
		})
		if transitionErr != nil {
			t.Fatal(transitionErr)
		}
	}

	transition("reconnect-version-1", "1", 0)

	providerDiscovery, err := NewStaticPeerDiscovery(providerHost)
	if err != nil {
		t.Fatal(err)
	}
	defer providerDiscovery.Close()

	consumerDiscovery, err := NewStaticPeerDiscovery(consumerHost, peer.AddrInfo{
		ID: providerHost.ID(), Addrs: providerHost.Addrs(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer consumerDiscovery.Close()

	providerSync, err := NewEntitySync(providerStore, providerHost, providerDiscovery)
	if err != nil {
		t.Fatal(err)
	}
	authorizer, err := NewPeerIDAllowlist(providerHost.ID())
	if err != nil {
		t.Fatal(err)
	}
	consumerSync, err := NewEntitySyncWithCustodyAuthorizer(consumerStore, consumerHost, consumerDiscovery, authorizer)
	if err != nil {
		t.Fatal(err)
	}

	root := entity.Identity().RootCID
	if err := providerSync.ProvideEntity(ctx, root); err != nil {
		t.Fatal(err)
	}
	first, err := consumerSync.SyncEntity(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if first.Version != 1 {
		t.Fatalf("initial synchronized version=%d, want 1", first.Version)
	}

	// Advance the authoritative provider while the consumer is disconnected.
	transition("reconnect-version-2", "2", 1)
	if err := providerSync.ProvideEntity(ctx, root); err != nil {
		t.Fatal(err)
	}
	if err := consumerHost.Network().ClosePeer(providerHost.ID()); err != nil {
		t.Fatalf("close peer connection: %v", err)
	}
	if got := consumerHost.Network().Connectedness(providerHost.ID()); got == 1 {
		t.Fatal("consumer remains connected after ClosePeer")
	}

	second, err := consumerSync.SyncEntity(ctx, root)
	if err != nil {
		t.Fatalf("synchronize after reconnect: %v", err)
	}
	if second.Version != 2 {
		t.Fatalf("recovered version=%d, want 2", second.Version)
	}

	records, err := consumerStore.LoadRecords(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("recovered records=%d, want 2", len(records))
	}
	if records[0].Evidence.TransitionID != "reconnect-version-2" ||
		records[1].Evidence.TransitionID != "reconnect-version-1" {
		t.Fatalf("unexpected causal history order: %q, %q",
			records[0].Evidence.TransitionID, records[1].Evidence.TransitionID)
	}

	recovered, err := RecoverEntity(ctx, ipfsConfig(consumerStore))
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Identity().RootCID != root {
		t.Fatalf("recovered RootCID=%q, want %q", recovered.Identity().RootCID, root)
	}
	if recovered.Snapshot().Version != 2 {
		t.Fatalf("recovered entity version=%d, want 2", recovered.Snapshot().Version)
	}
	if value, ok := recovered.Snapshot().Value("counter"); !ok || value != "2" {
		t.Fatalf("recovered counter=%q, present=%v; want 2", value, ok)
	}
}
