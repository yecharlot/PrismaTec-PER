// ES: Pulse es la señal ligera de evolución confirmada del organismo. Reutiliza
// el evento autenticado de cabeza de entidad; no transporta estado ni concede autoridad.
// EN: Pulse is the lightweight signal for a confirmed organism evolution. It reuses
// the authenticated entity-head event and carries neither state nor authority.
package per

// Pulse aliases the validated entity event delivered after successful outbox
// replication. Consumers retrieve the committed DAG through EntitySync.
type Pulse = EntityEvent

const PulseEntityCommitted EntityEventKind = EntityEventHead

// Pulses exposes the entity-head signal stream under the organism lifecycle name.
// It is the same receive-only stream as HeadEvents; callers should consume one view.
func (b *EntityEventBus) Pulses() <-chan Pulse {
	return b.HeadEvents()
}
