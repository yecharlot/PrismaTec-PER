package per

import (
	"context"
	"time"
)

// OutboxMessage is the immutable delivery envelope created with a committed transition.
// Its ID is deterministic for (RootCID, TransitionID), enabling downstream deduplication.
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

// OutboxStore durably leases immutable outbox messages.
// Claim preserves FIFO per RootCID; Ack and Retry validate lease ownership.
type OutboxStore interface {
	Claim(context.Context, string, int, time.Duration) ([]OutboxMessage, error)
	Ack(context.Context, string, string) error
	Retry(context.Context, string, string, time.Time, string) error
}

// AtomicOutboxPersister is the transition commit boundary. Implementations must
// persist the record, outbox envelope, and new entity head in one atomic storage batch.
// A successful return means all references are durable; an error must not advance the head.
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

func NewOutboxDispatcher(store OutboxStore, publisher Replicator) (*OutboxDispatcher, error) {
	if store == nil || publisher == nil {
		return nil, ErrInvalidConfig
	}
	return &OutboxDispatcher{store: store, publisher: publisher, clock: time.Now}, nil
}

// DispatchBatch leases and publishes up to limit messages. A crash after publication
// but before Ack can redeliver; this is intentional at-least-once behavior.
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
			delay := time.Second << minUint32(message.Attempts, 10)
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
	if value > maximum {
		return maximum
	}
	return value
}
