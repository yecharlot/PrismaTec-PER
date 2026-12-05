# Modelo de Replicación / Replication Model

## ES

Replicación distribuye evidencia y memoria entre custodios o réplicas; no decide por sí sola quién tiene autoridad. NodeID puede cambiar durante custodia y PeerID puede cambiar con el transporte, mientras RootCID permanece conceptual.

El Transition Engine llama al adaptador después de persistir y antes del commit local. La interfaz no define consenso, orden global, resolución de conflictos, selección de líder ni recuperación. Una implementación distribuida debe especificar idempotencia por TransitionID, reintentos, deduplicación, recuperación ante persistencia parcial y reglas de autoridad concurrente.

La meta es continuidad de entidad bajo movilidad de infraestructura, no replicación por sí misma.

## EN

Replication distributes evidence and memory among custodians or replicas; it does not decide who has authority. NodeID may change during custody and PeerID may change with transport, while RootCID remains conceptual.

The Transition Engine calls the adapter after persistence and before local commit. The interface defines no consensus, global ordering, conflict resolution, leader selection, or recovery. A distributed implementation must specify idempotency by TransitionID, retries, deduplication, partial-persistence recovery, and concurrent-authority rules.

The goal is entity continuity under infrastructure mobility, not replication for its own sake.
