package per

import (
	"context"
	"fmt"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
)

// TestStaticPeerReconnectCatchesUpMultipleOfflineTransitions verifies that a
// consumer can miss several authoritative transitions and later install the
// complete causal extension without changing the entity's RootCID.
func TestStaticPeerReconnectCatchesUpMultipleOfflineTransitions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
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
	applyTransition := func(id string, value uint64, expectedVersion uint64) {
		t.Helper()
		_, transitionErr := entity.RequestTransition(ctx, TransitionRequest{
			ID: id, ActorID: "owner", Capability: "write", ExpectedVersion: expectedVersion,
			Operation: testOperation(func(state *MutableState) error {
				state.Set("counter", fmt.Sprint(value))
				return nil
			}),
		})
		if transitionErr != nil {
			t.Fatal(transitionErr)
		}
	}

	applyTransition("offline-catchup-v1", 1, 0)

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
	consumerSync, err := NewEntitySyncWithCustodyAuthorizer(
		consumerStore, consumerHost, consumerDiscovery, authorizer,
	)
	if err != nil {
		t.Fatal(err)
	}

	root := entity.Identity().RootCID
	if err := providerSync.ProvideEntity(ctx, root); err != nil {
		t.Fatal(err)
	}
	initial, err := consumerSync.SyncEntity(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if initial.Version != 1 || initial.RootCID != root {
		t.Fatalf("initial manifest=(%s,%d), want (%s,1)", initial.RootCID, initial.Version, root)
	}

	// Keep the consumer offline while the authoritative entity advances three
	// more times. No event delivery is assumed; recovery must fetch the DAG.
	if err := consumerHost.Network().ClosePeer(providerHost.ID()); err != nil {
		t.Fatalf("disconnect consumer: %v", err)
	}
	for version := uint64(2); version <= 4; version++ {
		applyTransition(fmt.Sprintf("offline-catchup-v%d", version), version, version-1)
	}
	if err := providerSync.ProvideEntity(ctx, root); err != nil {
		t.Fatalf("publish latest entity after offline transitions: %v", err)
	}

	recoveredManifest, err := consumerSync.SyncEntity(ctx, root)
	if err != nil {
		t.Fatalf("synchronize after offline catch-up: %v", err)
	}
	if recoveredManifest.RootCID != root || recoveredManifest.Version != 4 {
		t.Fatalf("recovered manifest=(%s,%d), want (%s,4)",
			recoveredManifest.RootCID, recoveredManifest.Version, root)
	}

	records, err := consumerStore.LoadRecords(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 4 {
		t.Fatalf("durable records=%d, want 4", len(records))
	}
	for index, record := range records {
		expectedID := fmt.Sprintf("offline-catchup-v%d", index+1)
		if record.Evidence.TransitionID != expectedID {
			t.Fatalf("record[%d] transition=%q, want %q",
				index, record.Evidence.TransitionID, expectedID)
		}
		if record.Evidence.FromVersion != uint64(index) ||
			record.Evidence.ToVersion != uint64(index+1) {
			t.Fatalf("record[%d] versions=(%d,%d), want (%d,%d)",
				index, record.Evidence.FromVersion, record.Evidence.ToVersion, index, index+1)
		}
	}

	recovered, err := RecoverEntity(ctx, ipfsConfig(consumerStore))
	if err != nil {
		t.Fatal(err)
	}
	snapshot := recovered.Snapshot()
	if recovered.Identity().RootCID != root || snapshot.Version != 4 {
		t.Fatalf("recovered identity/version=(%s,%d), want (%s,4)",
			recovered.Identity().RootCID, snapshot.Version, root)
	}
	if value, ok := snapshot.Value("counter"); !ok || value != "4" {
		t.Fatalf("recovered counter=%q, present=%v; want 4", value, ok)
	}
	if history := recovered.History(); len(history) != 4 {
		t.Fatalf("recovered causal history=%d, want 4", len(history))
	}
}
