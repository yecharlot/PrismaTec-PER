package per

import (
	"context"
	"fmt"
)

// EntityEventReplicator decorates an existing Replicator. It emits a compact
// GossipSub head hint only after the downstream replication succeeds. Use it
// as the Replicator passed to NewOutboxDispatcher to connect durable transition
// outbox delivery with entity-head notifications.
type EntityEventReplicator struct {
	next  Replicator
	store EntityManifestReader
	bus   *EntityEventBus
}

var _ Replicator = (*EntityEventReplicator)(nil)

func NewEntityEventReplicator(next Replicator, store EntityManifestReader, bus *EntityEventBus) (*EntityEventReplicator, error) {
	if next == nil || store == nil || bus == nil {
		return nil, ErrInvalidConfig
	}
	return &EntityEventReplicator{next: next, store: store, bus: bus}, nil
}

// Replicate preserves the downstream replication contract. A failed
// replication never emits a head hint. If publishing the hint fails, the error
// is returned so OutboxDispatcher retries; downstream replication is therefore
// at-least-once and must remain idempotent, as required by the outbox contract.
func (r *EntityEventReplicator) Replicate(ctx context.Context, record Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if r == nil || r.next == nil || r.store == nil || r.bus == nil ||
		record.Identity.RootCID == "" || record.Snapshot.Version == 0 {
		return ErrInvalidConfig
	}
	if err := r.next.Replicate(ctx, record); err != nil {
		return err
	}
	manifest, err := r.store.EntityManifest(ctx, record.Identity.RootCID)
	if err != nil {
		return fmt.Errorf("per: load replicated entity head for event: %w", err)
	}
	if manifest.RootCID != record.Identity.RootCID || manifest.Version < record.Snapshot.Version {
		return ErrCorruptRecord
	}
	if err := r.bus.PublishEntityHead(ctx, manifest); err != nil {
		return fmt.Errorf("per: publish replicated entity head event: %w", err)
	}
	return nil
}
