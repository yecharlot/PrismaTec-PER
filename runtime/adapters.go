// ES: Los adaptadores expresan las fronteras durables y de distribución del runtime.
// EN: Adapters express the runtime's durable and distribution boundaries.
package per

import "context"

// Persister commits the entity record and its outbox message atomically.
// A production implementation must write both in one database transaction.
type Persister interface {
	PersistWithOutbox(context.Context, Record, OutboxMessage) error
}

// Replicator publishes a committed record to a remote replication boundary.
// This interface does not imply consensus or exactly-once delivery.
type Replicator interface {
	Replicate(context.Context, Record) error
}
