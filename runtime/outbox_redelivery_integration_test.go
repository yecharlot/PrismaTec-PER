package per

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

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
	publisher := &testReplicator{}
	if err := publisher.Replicate(ctx, first[0].Record); err != nil {
		t.Fatal(err)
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
	if err := publisher.Replicate(ctx, redelivered[0].Record); err != nil {
		t.Fatal(err)
	}
	if got := len(publisher.snapshot()); got != 2 {
		t.Fatalf("publication attempts=%d, want 2 (at-least-once redelivery)", got)
	}
	if err := reopened.Ack(ctx, redelivered[0].ID, "worker-after-restart"); err != nil {
		t.Fatal(err)
	}
	pending, err := reopened.PendingCount(ctx)
	if err != nil || pending != 0 {
		t.Fatalf("pending after recovered Ack=%d err=%v, want 0", pending, err)
	}
}
