package per

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestOutboxClaimIsExclusiveAndAckRequiresLeaseOwner(t *testing.T) {
	store := newTestOutbox()
	record := Record{Identity: Identity{RootCID: "root:lease"}, Snapshot: Snapshot{Version: 1}}
	store.enqueue(OutboxMessage{ID: "message-1", RootCID: "root:lease", Sequence: 1, Record: record})

	first, err := store.Claim(context.Background(), "worker-a", 1, time.Minute)
	if err != nil || len(first) != 1 { t.Fatalf("first claim = %d, %v", len(first), err) }
	second, err := store.Claim(context.Background(), "worker-b", 1, time.Minute)
	if err != nil || len(second) != 0 { t.Fatalf("second worker claim = %d, %v; want no leased message", len(second), err) }
	if err := store.Ack(context.Background(), "message-1", "worker-b"); !errors.Is(err, ErrOutboxLeaseLost) {
		t.Fatalf("Ack by non-owner = %v, want %v", err, ErrOutboxLeaseLost)
	}
	if err := store.Ack(context.Background(), "message-1", "worker-a"); err != nil { t.Fatalf("Ack by lease owner: %v", err) }
	if got := store.pending(); got != 0 { t.Fatalf("pending messages = %d, want 0", got) }
}

func TestOutboxDispatcherAcknowledgesSuccessfulDelivery(t *testing.T) {
	store := newTestOutbox()
	record := Record{Identity: Identity{RootCID: "root:dispatch"}, Snapshot: Snapshot{Version: 1}}
	store.enqueue(OutboxMessage{ID: "message-1", RootCID: "root:dispatch", Sequence: 1, Record: record})
	publisher := &testReplicator{}
	dispatcher, err := NewOutboxDispatcher(store, publisher)
	if err != nil { t.Fatal(err) }
	delivered, err := dispatcher.DispatchBatch(context.Background(), "worker-a", 5, time.Minute)
	if err != nil || delivered != 1 { t.Fatalf("DispatchBatch() = %d, %v; want 1", delivered, err) }
	if got := store.pending(); got != 0 { t.Fatalf("pending messages = %d, want 0", got) }
	if got := len(publisher.snapshot()); got != 1 { t.Fatalf("published records = %d, want 1", got) }
}
