package per

import (
	"context"
	"encoding/json"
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
	if err != nil {
		t.Fatal(err)
	}
	request := TransitionRequest{
		ID: "same-transition", ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "1")
			return nil
		}),
	}
	if _, err := entity.RequestTransition(ctx, request); err != nil {
		t.Fatal(err)
	}
	request.ExpectedVersion = 1
	request.Operation = testOperation(func(state *MutableState) error {
		state.Set("counter", "2")
		return nil
	})
	if _, err := entity.RequestTransition(ctx, request); !errors.Is(err, ErrOutboxMessageExists) {
		t.Fatalf("duplicate message error=%v, want ErrOutboxMessageExists", err)
	}
	if got := entity.Snapshot().Version; got != 1 {
		t.Fatalf("entity advanced after duplicate message: version=%d, want 1", got)
	}
	records, err := store.LoadRecords(ctx, entity.Identity().RootCID)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Snapshot.Version != 1 {
		t.Fatalf("records after rejected duplicate=%d, want only version 1", len(records))
	}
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

func TestIPFSRecoveryRestoresLatestCustodianIdentity(t *testing.T) {
	ctx := context.Background()
	store := openIPFSStoreAt(t, filepath.Join(t.TempDir(), "custody-store"))
	entity, err := NewEntity(ipfsConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	first, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "before-custody", ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "1")
			return nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	snapshot := Snapshot{Version: 2, values: map[string]string{"counter": "2"}}
	request := TransitionRequest{ID: "custody-change", ActorID: "owner"}
	evidence, err := makeEvidence(entity.Identity().RootCID, request, 1, snapshot, first.Hash)
	if err != nil {
		t.Fatal(err)
	}
	identity := Identity{RootCID: entity.Identity().RootCID, NodeID: "node:b", PeerID: "peer:b"}
	record := Record{Identity: identity, Snapshot: snapshot, Evidence: evidence}
	message := OutboxMessage{
		ID: outboxMessageID(identity.RootCID, request.ID),
		RootCID: identity.RootCID,
		TransitionID: request.ID,
		Sequence: 2,
		Record: record,
	}
	if err := store.PersistWithOutbox(ctx, record, message); err != nil {
		t.Fatal(err)
	}

	recovered, err := RecoverEntity(ctx, ipfsConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	if got := recovered.Identity().NodeID; got != "node:b" {
		t.Fatalf("recovered NodeID=%q, want latest custodian node:b", got)
	}
	if got := recovered.Identity().PeerID; got != "peer:b" {
		t.Fatalf("recovered PeerID=%q, want latest peer:b", got)
	}
	if got := recovered.Snapshot().Version; got != 2 {
		t.Fatalf("recovered version=%d, want 2", got)
	}
}


func TestIPFSRetryStateSurvivesRestartWithStableMessageID(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "retry-store")
	store := openIPFSStoreAt(t, path)
	entity, err := NewEntity(ipfsConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "retry-transition", ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "1")
			return nil
		}),
	}); err != nil {
		t.Fatal(err)
	}
	first, err := store.Claim(ctx, "worker-a", 1, time.Minute)
	if err != nil || len(first) != 1 {
		t.Fatalf("initial claim=%v err=%v", first, err)
	}
	if err := store.Retry(ctx, first[0].ID, "worker-a", time.Now().Add(-time.Second), "peer unavailable"); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	retried, err := reopened.Claim(ctx, "worker-b", 1, time.Minute)
	if err != nil || len(retried) != 1 {
		t.Fatalf("retry claim=%v err=%v", retried, err)
	}
	if retried[0].ID != first[0].ID || retried[0].Attempts != 1 || retried[0].LastError != "peer unavailable" {
		t.Fatalf("retry metadata not recovered: id=%q attempts=%d error=%q", retried[0].ID, retried[0].Attempts, retried[0].LastError)
	}
	if err := reopened.Ack(ctx, retried[0].ID, "worker-b"); err != nil {
		t.Fatal(err)
	}
}

func TestIPFSOutboxClaimCursorPreventsRootStarvation(t *testing.T) {
	ctx := context.Background()
	store := openIPFSStoreAt(t, filepath.Join(t.TempDir(), "fair-claim-store"))
	for _, root := range []RootCID{"root:a", "root:b"} {
		config := ipfsConfig(store)
		config.Identity.RootCID = root
		entity, err := NewEntity(config)
		if err != nil { t.Fatal(err) }
		_, err = entity.RequestTransition(ctx, TransitionRequest{
			ID: "transition-" + string(root), ActorID: "owner", Capability: "write", ExpectedVersion: 0,
			Operation: testOperation(func(state *MutableState) error {
				state.Set("root", string(root))
				return nil
			}),
		})
		if err != nil { t.Fatal(err) }
	}
	first, err := store.Claim(ctx, "worker-a", 1, time.Minute)
	if err != nil || len(first) != 1 || first[0].RootCID != "root:a" {
		t.Fatalf("first claim=%v err=%v, want root:a", first, err)
	}
	second, err := store.Claim(ctx, "worker-b", 1, time.Minute)
	if err != nil || len(second) != 1 || second[0].RootCID != "root:b" {
		t.Fatalf("second claim=%v err=%v, want root:b despite root:a remaining leased", second, err)
	}
}



func TestLoadRecordAndMessageRejectsTamperedEnvelopeRecord(t *testing.T) {
	ctx := context.Background()
	store := openIPFSStoreAt(t, filepath.Join(t.TempDir(), "tampered-envelope-store"))
	defer store.Close()

	config := ipfsConfig(store)
	config.Identity.RootCID = "root:tampered-envelope"
	entity, err := NewEntity(config)
	if err != nil {
		t.Fatal(err)
	}
	_, err = entity.RequestTransition(ctx, TransitionRequest{
		ID: "transition-tampered-envelope", ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "1")
			return nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	commits, err := store.loadCommits(ctx, entity.Identity().RootCID)
	if err != nil || len(commits) != 1 {
		t.Fatalf("load commits=%v err=%v", commits, err)
	}
	_, message, err := store.loadRecordAndMessage(ctx, commits[0])
	if err != nil {
		t.Fatal(err)
	}
	message.Record.Snapshot.values = map[string]string{"counter": "999"}
	payload, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := store.db.Batch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tamperedCID, err := store.putBlock(ctx, batch, payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := batch.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	tamperedCommit := commits[0]
	tamperedCommit.OutboxCID = tamperedCID
	if _, _, err := store.loadRecordAndMessage(ctx, tamperedCommit); !errors.Is(err, ErrCorruptRecord) {
		t.Fatalf("loadRecordAndMessage error=%v, want ErrCorruptRecord", err)
	}
}

func TestOutboxRedeliversAfterPublishBeforeAckCrash(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "publish-before-ack-store")
	store, err := OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
	entity, err := NewEntity(ipfsConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "publish-before-ack", ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "1")
			return nil
		}),
	}); err != nil {
		t.Fatal(err)
	}

	// Simulate successful remote publication followed by a process crash before
	// the local Ack can be committed.
	first, err := store.Claim(ctx, "worker-before-crash", 1, time.Nanosecond)
	if err != nil || len(first) != 1 {
		t.Fatalf("initial claim=%v err=%v", first, err)
	}
	publishedID := first[0].ID
	publishedEvidence := first[0].Record.Evidence.Hash
	if publishedID == "" || publishedEvidence == "" {
		t.Fatalf("claimed message lacks stable identity/evidence: %+v", first[0])
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	time.Sleep(2 * time.Millisecond)

	redelivered, err := reopened.Claim(ctx, "worker-after-restart", 1, time.Minute)
	if err != nil || len(redelivered) != 1 {
		t.Fatalf("redelivery claim=%v err=%v", redelivered, err)
	}
	if redelivered[0].ID != publishedID ||
		redelivered[0].Record.Evidence.Hash != publishedEvidence ||
		redelivered[0].Record.Snapshot.Version != 1 {
		t.Fatalf("redelivery changed message identity or payload: first=(%s,%s), second=(%s,%s)",
			publishedID, publishedEvidence, redelivered[0].ID, redelivered[0].Record.Evidence.Hash)
	}
	if err := reopened.Ack(ctx, redelivered[0].ID, "worker-after-restart"); err != nil {
		t.Fatal(err)
	}
	pending, err := reopened.PendingCount(ctx)
	if err != nil || pending != 0 {
		t.Fatalf("pending after recovered Ack=%d err=%v, want 0", pending, err)
	}
}
