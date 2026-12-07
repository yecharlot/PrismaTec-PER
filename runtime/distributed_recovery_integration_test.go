package per

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
)

// This test composes the durable store, signed manifest, block exchange,
// custody policy and recovery path across three independent node stores.
// It deliberately uses explicit provider addresses: it tests transport and
// custody recovery, not multicast discovery or Internet/NAT reachability.
func TestThreeNodeCustodyRecoveryAfterProviderStoreRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	newHost := func() host.Host {
		h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	providerHost := newHost()
	consumerBHost := newHost()
	consumerCHost := newHost()
	defer providerHost.Close()
	defer consumerBHost.Close()
	defer consumerCHost.Close()

	providerPath := filepath.Join(t.TempDir(), "provider")
	consumerBPath := filepath.Join(t.TempDir(), "consumer-b")
	consumerCPath := filepath.Join(t.TempDir(), "consumer-c")

	providerStore, err := OpenIPFSStore(providerPath)
	if err != nil {
		t.Fatal(err)
	}
	providerStoreOpen := true
	defer func() {
		if providerStoreOpen {
			_ = providerStore.Close()
		}
	}()
	consumerBStore, err := OpenIPFSStore(consumerBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = consumerBStore.Close() }()
	consumerCStore, err := OpenIPFSStore(consumerCPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = consumerCStore.Close() }()

	entity, err := NewEntity(ipfsConfig(providerStore))
	if err != nil {
		t.Fatal(err)
	}
	root := entity.Identity().RootCID
	for i := uint64(0); i < 4; i++ {
		value := string(rune('1' + i))
		_, err := entity.RequestTransition(ctx, TransitionRequest{
			ID: "three-node-" + value, ActorID: "owner", Capability: "write",
			ExpectedVersion: i,
			Operation: testOperation(func(state *MutableState) error {
				state.Set("counter", value)
				return nil
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	providerSync, err := NewEntitySync(providerStore, providerHost, testContentRouting{})
	if err != nil {
		t.Fatal(err)
	}
	providerInfo := peer.AddrInfo{ID: providerHost.ID(), Addrs: providerHost.Addrs()}
	providers := testContentRouting{providers: []peer.AddrInfo{providerInfo}}

	allowProvider, err := NewPeerIDAllowlist(providerHost.ID())
	if err != nil {
		t.Fatal(err)
	}
	consumerBSync, err := NewEntitySyncWithCustodyAuthorizer(
		consumerBStore, consumerBHost, providers, allowProvider,
	)
	if err != nil {
		t.Fatal(err)
	}
	consumerCSync, err := NewEntitySyncWithCustodyAuthorizer(
		consumerCStore, consumerCHost, providers, allowProvider,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := providerSync.ProvideEntity(ctx, root); err != nil {
		t.Fatal(err)
	}
	for name, syncer := range map[string]*EntitySync{"B": consumerBSync, "C": consumerCSync} {
		manifest, err := syncer.SyncEntity(ctx, root)
		if err != nil {
			t.Fatalf("node %s initial synchronization: %v", name, err)
		}
		if manifest.Version != 4 || manifest.RootCID != root {
			t.Fatalf("node %s manifest=(%s,%d), want (%s,4)", name, manifest.RootCID, manifest.Version, root)
		}
	}

	// Simulate a provider datastore restart while its libp2p host and transport
	// identity remain available. The reopened store must serve the same entity.
	if err := providerStore.Close(); err != nil {
		t.Fatal(err)
	}
	providerStoreOpen = false
	providerStore, err = OpenIPFSStore(providerPath)
	if err != nil {
		t.Fatal(err)
	}
	providerStoreOpen = true
	providerSync, err = NewEntitySync(providerStore, providerHost, testContentRouting{})
	if err != nil {
		t.Fatal(err)
	}
	if err := providerSync.ProvideEntity(ctx, root); err != nil {
		t.Fatalf("provider re-announcement after restart: %v", err)
	}

	// Both independent custodians synchronize again from the restarted provider.
	for name, syncer := range map[string]*EntitySync{"B": consumerBSync, "C": consumerCSync} {
		manifest, err := syncer.SyncEntity(ctx, root)
		if err != nil {
			t.Fatalf("node %s resynchronization after provider restart: %v", name, err)
		}
		if manifest.Version != 4 || manifest.RootCID != root {
			t.Fatalf("node %s post-restart manifest=(%s,%d), want (%s,4)", name, manifest.RootCID, manifest.Version, root)
		}
	}

	// Restart each consumer's durable store and reconstruct the entity without
	// relying on the original in-memory Entity or on the provider being online.
	if err := consumerBStore.Close(); err != nil {
		t.Fatal(err)
	}
	consumerBStore, err = OpenIPFSStore(consumerBPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := consumerCStore.Close(); err != nil {
		t.Fatal(err)
	}
	consumerCStore, err = OpenIPFSStore(consumerCPath)
	if err != nil {
		t.Fatal(err)
	}

	for name, store := range map[string]*IPFSStore{"B": consumerBStore, "C": consumerCStore} {
		recovered, err := RecoverEntity(ctx, ipfsConfig(store))
		if err != nil {
			t.Fatalf("node %s local recovery: %v", name, err)
		}
		snapshot := recovered.Snapshot()
		if recovered.Identity().RootCID != root || snapshot.Version != 4 {
			t.Fatalf("node %s recovered identity/version=(%s,%d), want (%s,4)",
				name, recovered.Identity().RootCID, snapshot.Version, root)
		}
		if value, _ := snapshot.Value("counter"); value != "4" {
			t.Fatalf("node %s recovered counter=%q, want 4", name, value)
		}
		history := recovered.History()
		if len(history) != 4 {
			t.Fatalf("node %s recovered history length=%d, want 4", name, len(history))
		}
		for index, evidence := range history {
			if evidence.FromVersion != uint64(index) || evidence.ToVersion != uint64(index+1) {
				t.Fatalf("node %s history[%d] versions=(%d,%d), want (%d,%d)",
					name, index, evidence.FromVersion, evidence.ToVersion, index, index+1)
			}
			if index > 0 && evidence.PreviousHash != history[index-1].Hash {
				t.Fatalf("node %s history[%d] does not link to previous evidence", name, index)
			}
		}
		records, err := store.LoadRecords(ctx, root)
		if err != nil {
			t.Fatalf("node %s load durable records: %v", name, err)
		}
		if len(records) != 4 {
			t.Fatalf("node %s durable record count=%d, want 4", name, len(records))
		}
	}
}
