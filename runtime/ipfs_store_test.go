package per

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func openIPFSStoreAt(t *testing.T, path string) *IPFSStore {
	t.Helper()
	store, err := OpenIPFSStore(path)
	if err != nil { t.Fatal(err) }
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func ipfsConfig(store *IPFSStore) Config {
	return Config{
		Identity: Identity{RootCID: "root:ipfs-durable", NodeID: "node:a", PeerID: "peer:a"},
		Authority: NewAuthority("owner", nil),
		Initial: map[string]string{"counter": "0"},
		Authenticator: allowAllAuthenticator{},
		Persister: store, Outbox: store,
	}
}

func TestIPFSContentCIDUsesCIDv1RawSHA256AndVerifiesBlocks(t *testing.T) {
	ctx := context.Background()
	store := openIPFSStoreAt(t, filepath.Join(t.TempDir(), "blocks"))
	content := []byte("persistent entity block")
	contentCID, err := store.PutBlock(ctx, content)
	if err != nil { t.Fatal(err) }
	if len(contentCID) == 0 || contentCID[:1] != "b" { t.Fatalf("expected base32 CIDv1, got %q", contentCID) }
	got, err := store.GetBlock(ctx, contentCID)
	if err != nil { t.Fatal(err) }
	if string(got) != string(content) { t.Fatalf("block=%q, want %q", got, content) }
	if _, err := store.GetBlock(ctx, "not-a-cid"); err == nil { t.Fatal("invalid CID unexpectedly accepted") }
}

func TestIPFSCommitSurvivesRestartRecoversEntityAndResumesOutbox(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "entity-store")
	store := openIPFSStoreAt(t, path)
	entity, err := NewEntity(ipfsConfig(store))
	if err != nil { t.Fatal(err) }
	for i := uint64(0); i < 2; i++ {
		value := string(rune('1' + i))
		_, err := entity.RequestTransition(ctx, TransitionRequest{
			ID: "transition-" + value, ActorID: "owner", Capability: "write", ExpectedVersion: i,
			Operation: testOperation(func(state *MutableState) error { state.Set("counter", value); return nil }),
		})
		if err != nil { t.Fatal(err) }
	}
	if err := store.Close(); err != nil { t.Fatal(err) }

	reopened, err := OpenIPFSStore(path)
	if err != nil { t.Fatal(err) }
	defer reopened.Close()
	recovered, err := RecoverEntity(ctx, ipfsConfig(reopened))
	if err != nil { t.Fatal(err) }
	if got := recovered.Snapshot().Version; got != 2 { t.Fatalf("recovered version=%d, want 2", got) }
	if got, _ := recovered.Snapshot().Value("counter"); got != "2" { t.Fatalf("recovered counter=%q, want 2", got) }
	if got := len(recovered.History()); got != 2 { t.Fatalf("recovered history=%d, want 2", got) }
	pending, err := reopened.PendingCount(ctx)
	if err != nil || pending != 2 { t.Fatalf("pending=%d err=%v, want 2", pending, err) }

	publisher := &testReplicator{}
	dispatcher, err := NewOutboxDispatcher(reopened, publisher)
	if err != nil { t.Fatal(err) }
	for expected := 1; expected <= 2; expected++ {
		delivered, err := dispatcher.DispatchBatch(ctx, "restart-worker", 10, time.Minute)
		if err != nil || delivered != 1 { t.Fatalf("dispatch %d: delivered=%d err=%v", expected, delivered, err) }
	}
	if got := len(publisher.snapshot()); got != 2 { t.Fatalf("published=%d, want 2", got) }
	pending, err = reopened.PendingCount(ctx)
	if err != nil || pending != 0 { t.Fatalf("pending after dispatch=%d err=%v, want 0", pending, err) }
}

func TestIPFSOutboxPreservesFIFOAndLeaseOwnership(t *testing.T) {
	ctx := context.Background()
	store := openIPFSStoreAt(t, filepath.Join(t.TempDir(), "fifo-store"))
	entity, err := NewEntity(ipfsConfig(store))
	if err != nil { t.Fatal(err) }
	for i := uint64(0); i < 2; i++ {
		value := string(rune('1' + i))
		_, err := entity.RequestTransition(ctx, TransitionRequest{
			ID: "fifo-" + value, ActorID: "owner", Capability: "write", ExpectedVersion: i,
			Operation: testOperation(func(state *MutableState) error { state.Set("counter", value); return nil }),
		})
		if err != nil { t.Fatal(err) }
	}
	first, err := store.Claim(ctx, "worker-a", 10, time.Minute)
	if err != nil || len(first) != 1 || first[0].Sequence != 1 { t.Fatalf("first claim=%v err=%v", first, err) }
	second, err := store.Claim(ctx, "worker-b", 10, time.Minute)
	if err != nil || len(second) != 0 { t.Fatalf("later sequence passed an active lease: %v err=%v", second, err) }
	if err := store.Ack(ctx, first[0].ID, "worker-b"); !errors.Is(err, ErrOutboxLeaseLost) { t.Fatalf("foreign Ack=%v, want lease lost", err) }
	if err := store.Ack(ctx, first[0].ID, "worker-a"); err != nil { t.Fatal(err) }
	second, err = store.Claim(ctx, "worker-b", 10, time.Minute)
	if err != nil || len(second) != 1 || second[0].Sequence != 2 { t.Fatalf("second claim=%v err=%v", second, err) }
}

func TestIPFSOutboxRejectsDuplicateTransitionMessageWithoutAdvancingHead(t *testing.T) {
	ctx := context.Background()
	store := openIPFSStoreAt(t, filepath.Join(t.TempDir(), "atomic-store"))
	entity, err := NewEntity(ipfsConfig(store))
	if err != nil { t.Fatal(err) }
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "same-transition", ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error { state.Set("counter", "1"); return nil }),
	}); err != nil { t.Fatal(err) }

	record := Record{
		Identity: entity.Identity(),
		Snapshot: Snapshot{Version: 2, values: map[string]string{"counter": "2"}},
		Evidence: Evidence{RootCID: entity.Identity().RootCID, TransitionID: "different", FromVersion: 1, ToVersion: 2},
	}
	message := OutboxMessage{
		ID: outboxMessageID(record.Identity.RootCID, "same-transition"),
		RootCID: record.Identity.RootCID, TransitionID: "different", Sequence: 2, Record: record,
	}
	if err := store.PersistWithOutbox(ctx, record, message); !errors.Is(err, ErrOutboxMessageExists) {
		t.Fatalf("duplicate message error=%v, want ErrOutboxMessageExists", err)
	}
	records, err := store.LoadRecords(ctx, entity.Identity().RootCID)
	if err != nil { t.Fatal(err) }
	if len(records) != 1 || records[0].Snapshot.Version != 1 { t.Fatalf("records after rejected duplicate=%d, want only version 1", len(records)) }
}

func TestIPFSExpiredLeaseCanBeRecoveredAfterRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "lease-store")
	store := openIPFSStoreAt(t, path)
	entity, err := NewEntity(ipfsConfig(store))
	if err != nil { t.Fatal(err) }
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "lease-transition", ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error { state.Set("counter", "1"); return nil }),
	}); err != nil { t.Fatal(err) }
	claimed, err := store.Claim(ctx, "worker-old", 1, time.Nanosecond)
	if err != nil || len(claimed) != 1 { t.Fatalf("claim=%v err=%v", claimed, err) }
	if err := store.Close(); err != nil { t.Fatal(err) }
	reopened, err := OpenIPFSStore(path)
	if err != nil { t.Fatal(err) }
	defer reopened.Close()
	time.Sleep(2 * time.Millisecond)
	reclaimed, err := reopened.Claim(ctx, "worker-new", 1, time.Minute)
	if err != nil || len(reclaimed) != 1 || reclaimed[0].ID != claimed[0].ID {
		t.Fatalf("reclaimed=%v err=%v", reclaimed, err)
	}
	if err := reopened.Ack(ctx, reclaimed[0].ID, "worker-old"); !errors.Is(err, ErrOutboxLeaseLost) {
		t.Fatalf("old worker Ack=%v, want lease lost", err)
	}
}
