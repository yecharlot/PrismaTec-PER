package per

import (
	"context"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestEntitySyncIncompleteRemoteDAGPreservesLocalHistoryWithoutPersistingPartialBlocks(t *testing.T) {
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

	const root RootCID = "root:incomplete-dag-preserves-local"
	providerConfig := ipfsConfig(providerStore)
	providerConfig.Identity.RootCID = root
	providerEntity, err := NewEntity(providerConfig)
	if err != nil {
		t.Fatal(err)
	}
	_, err = providerEntity.RequestTransition(ctx, TransitionRequest{
		ID: "shared-version-1", ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "1")
			return nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	providerSync, err := NewEntitySync(providerStore, providerHost, testContentRouting{})
	if err != nil {
		t.Fatal(err)
	}
	policy, err := NewPeerIDAllowlist(providerHost.ID())
	if err != nil {
		t.Fatal(err)
	}
	consumerSync, err := NewEntitySyncWithCustodyAuthorizer(
		consumerStore,
		consumerHost,
		testContentRouting{providers: []peer.AddrInfo{{ID: providerHost.ID(), Addrs: providerHost.Addrs()}}},
		policy,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := providerSync.ProvideEntity(ctx, root); err != nil {
		t.Fatal(err)
	}
	if manifest, err := consumerSync.SyncEntity(ctx, root); err != nil {
		t.Fatalf("initial complete synchronization: %v", err)
	} else if manifest.Version != 1 {
		t.Fatalf("initial synchronized version=%d, want 1", manifest.Version)
	}

	_, err = providerEntity.RequestTransition(ctx, TransitionRequest{
		ID: "provider-version-2", ActorID: "owner", Capability: "write", ExpectedVersion: 1,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "2")
			return nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := providerSync.ProvideEntity(ctx, root); err != nil {
		t.Fatal(err)
	}

	commits, err := providerStore.loadCommits(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 2 || commits[0].Version != 2 {
		t.Fatalf("provider commits=%v, want versions 2 and 1", commits)
	}
	remoteHead := commits[0]
	remoteHeadCID, err := providerStore.loadHead(ctx, root)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate a signed, discoverable v2 manifest whose DAG is incomplete:
	// the provider still serves its v2 manifest and commit, but has lost the
	// v2 record block required to validate/install that head.
	providerStore.mu.Lock()
	err = providerStore.db.Delete(ctx, blockKey(remoteHead.ContentCID))
	providerStore.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := consumerSync.SyncEntity(ctx, root); err == nil {
		t.Fatal("incomplete remote DAG was accepted")
	}
	localManifest, err := consumerStore.EntityManifest(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if localManifest.Version != 1 {
		t.Fatalf("local head version=%d after failed sync, want 1", localManifest.Version)
	}
	records, err := consumerStore.LoadRecords(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Evidence.TransitionID != "shared-version-1" {
		t.Fatalf("valid local history changed after failed sync: %+v", records)
	}
	if has, err := consumerStore.HasBlock(ctx, remoteHeadCID); err != nil {
		t.Fatal(err)
	} else if has {
		t.Fatal("failed synchronization persisted the uncommitted remote head block")
	}
	if has, err := consumerStore.HasBlock(ctx, remoteHead.ContentCID); err != nil {
		t.Fatal(err)
	} else if has {
		t.Fatal("failed synchronization persisted the missing remote record block")
	}
	if has, err := consumerStore.HasBlock(ctx, remoteHead.OutboxCID); err != nil {
		t.Fatal(err)
	} else if has {
		t.Fatal("failed synchronization persisted the uncommitted remote outbox block")
	}
}
