// ES: Los adaptadores expresan las fronteras de persistencia y distribución.
// EN: Adapters express persistence and distribution boundaries.
package per

import "context"

// Persister stores a transition and its outbox envelope at one durable commit point.
type Persister interface {
	PersistWithOutbox(context.Context, Record, OutboxMessage) error
}

// Replicator publishes a committed record to a remote peer boundary.
// It does not imply consensus or exactly-once delivery.
type Replicator interface {
	Replicate(context.Context, Record) error
}
