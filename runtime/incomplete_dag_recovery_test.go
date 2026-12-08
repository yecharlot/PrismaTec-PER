package per

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	datastore "github.com/ipfs/go-datastore"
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
	manifest, err := providerStore.EntityManifest(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if err := providerSync.signManifest(&manifest); err != nil {
		t.Fatal(err)
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}

	// Keep serving the already signed manifest after removing a required block.
	// This models a valid advertised head whose remote DAG becomes incomplete.
	providerHost.SetStreamHandler(entityManifestProtocol, func(stream network.Stream) {
		defer stream.Close()
		_ = stream.SetDeadline(time.Now().Add(exchangeTimeout))
		var size uint16
		if err := binary.Read(stream, binary.BigEndian, &size); err != nil || size == 0 || size > 1024 {
			_ = writeExchangeError(stream)
			return
		}
		rootBytes := make([]byte, size)
		if _, err := io.ReadFull(stream, rootBytes); err != nil || RootCID(rootBytes) != root {
			_ = writeExchangeError(stream)
			return
		}
		if _, err := stream.Write([]byte{0}); err != nil {
			return
		}
		if err := binary.Write(stream, binary.BigEndian, uint32(len(manifestBytes))); err != nil {
			return
		}
		_, _ = stream.Write(manifestBytes)
	})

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

	// Failed staging must not leave retention metadata or secondary indexes
	// behind, even when the commit block was fetched before the missing record.
	for _, contentCID := range []string{remoteHeadCID, remoteHead.ContentCID, remoteHead.OutboxCID} {
		if _, err := consumerStore.db.Get(ctx, pinKey(contentCID)); !errors.Is(err, datastore.ErrNotFound) {
			if err != nil {
				t.Fatalf("read pin for uncommitted block %s: %v", contentCID, err)
			}
			t.Fatalf("failed synchronization left a pin for uncommitted block %s", contentCID)
		}
	}

	if _, err := consumerStore.db.Get(ctx, messageIDKey(outboxMessageID(root, "provider-version-2"))); !errors.Is(err, datastore.ErrNotFound) {
		if err != nil {
			t.Fatalf("read uncommitted outbox message index: %v", err)
		}
		t.Fatal("failed synchronization left an outbox message index for provider version 2")
	}
	localCommits, err := consumerStore.loadCommits(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(localCommits) != 1 {
		t.Fatalf("local commit count after failed synchronization=%d, want 1", len(localCommits))
	}
	localOutboxCID, err := consumerStore.db.Get(ctx, messageIDKey(outboxMessageID(root, "shared-version-1")))
	if err != nil {
		t.Fatalf("existing local outbox index was lost: %v", err)
	}
	if string(localOutboxCID) != localCommits[0].OutboxCID {
		t.Fatalf("existing local outbox index points to %s, want %s", localOutboxCID, localCommits[0].OutboxCID)
	}
	roots, err := consumerStore.loadRoots(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(roots) != 1 || roots[0] != root {
		t.Fatalf("RootCID index after failed synchronization=%v, want only %s", roots, root)
	}
}
