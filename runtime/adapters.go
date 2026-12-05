// ES: Los puertos de persistencia y replicación nombran dependencias externas del
// runtime. Mantenerlos separados hace explícitas las fronteras de infraestructura.
// EN: Persistence and replication ports name the runtime's external dependencies.
// Keeping them separate makes infrastructure boundaries explicit.
package per

import "context"

// Persister stores a transition record before the entity commits it locally.
// ES: Una implementación de producción debe ofrecer durabilidad e idempotencia.
// EN: A production implementation must provide durability and idempotency.
type Persister interface {
	Persist(context.Context, Record) error
}

// Replicator propagates a transition record to the configured replication boundary.
// ES: La interfaz no implica consenso; la política de consistencia es responsabilidad del adaptador.
// EN: This interface does not imply consensus; consistency policy belongs to the adapter.
type Replicator interface {
	Replicate(context.Context, Record) error
}

// Reconciler is an optional extension implemented by restart-aware replicators.
// It rebuilds missing outbox entries from the authoritative local journal and
// retries all unacknowledged records before the recovered entity becomes usable.
type Reconciler interface {
	Reconcile(context.Context, []Record) error
}

// DurableReconciler explicitly identifies a reconciler whose pending-delivery state
// survives process restart. Read-only custody relay recovery requires this stronger port.
type DurableReconciler interface {
	Reconciler
	DurableReconciliation()
}
