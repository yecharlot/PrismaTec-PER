package per

import (
	"context"
	"time"
)

// OutboxMessage is the immutable delivery envelope created with a committed transition.
// Its ID is deterministic for (RootCID, TransitionID), enabling deduplication downstream.
type OutboxMessage struct {
	ID           string    `json:"id"`
	RootCID      RootCID   `json:"root_cid"`
	TransitionID string    `json:"transition_id"`
	Sequence     uint64    `json:"sequence"`
	Record       Record    `json:"record"`
	CreatedAt    time.Time `json:"created_at"`
	Attempts     uint32    `json:"attempts,omitempty"`
	LastError    string    `json:"last_error,omitempty"`
}

// OutboxStore is the durable queue API used by dispatchers.
// Claim must atomically lease pending/expired messages to one worker and preserve FIFO order per RootCID.
// A later sequence must not be leased while an earlier sequence for that RootCID is pending or leased.
// Ack and Retry must verify that worker still owns the lease.
type OutboxStore interface {
	Claim(context.Context, string, int, time.Duration) ([]OutboxMessage, error)
	Ack(context.Context, string, string) error
	Retry(context.Context, string, string, time.Time, string) error
}

// AtomicOutboxPersister is the transition commit boundary.
// Implementations MUST persist Record and enqueue OutboxMessage in ONE database transaction.
// Returning nil means both are durable; returning an error means neither is committed.
type AtomicOutboxPersister interface {
	PersistWithOutbox(context.Context, Record, OutboxMessage) error
}

// OutboxDispatcher publishes leased messages with at-least-once delivery semantics.
// Consumers must deduplicate by OutboxMessage.ID or Evidence.Hash.
type OutboxDispatcher struct {
	store     OutboxStore
	publisher Replicator
	clock     func() time.Time
}

// NewOutboxDispatcher validates the durable queue and destination publisher.
func NewOutboxDispatcher(store OutboxStore, publisher Replicator) (*OutboxDispatcher, error) {
	if store == nil || publisher == nil {
		return nil, ErrInvalidConfig
	}
	return &OutboxDispatcher{store: store, publisher: publisher, clock: time.Now}, nil
}

// DispatchBatch leases and publishes up to limit messages.
// Failed deliveries are returned to the queue with exponential backoff.
// A crash after publish but before Ack can redeliver; this is intentional at-least-once behavior.
func (d *OutboxDispatcher) DispatchBatch(ctx context.Context, workerID string, limit int, lease time.Duration) (int, error) {
	if workerID == "" || limit <= 0 || lease <= 0 {
		return 0, ErrInvalidOutboxClaim
	}
	messages, err := d.store.Claim(ctx, workerID, limit, lease)
	if err != nil {
		return 0, err
	}
	delivered := 0
	var firstErr error
	for _, message := range messages {
		if err := d.publisher.Replicate(ctx, message.Record); err != nil {
			if message.Attempts < ^uint32(0) {
				message.Attempts++
			}
			attempt := message.Attempts + 1
			if attempt == 0 { attempt = ^uint32(0) }
			delay := time.Second << minUint32(attempt-1, 10)
			retryErr := d.store.Retry(ctx, message.ID, workerID, d.clock().Add(delay), err.Error())
			if retryErr != nil && firstErr == nil {
				firstErr = retryErr
			} else if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if err := d.store.Ack(ctx, message.ID, workerID); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		delivered++
	}
	return delivered, firstErr
}

func minUint32(value, maximum uint32) uint32 {
	if value > maximum { return maximum }
	return value
}
