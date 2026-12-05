# Transition Engine

## ES

### Qué hace
Es la única puerta de mutación. `RequestTransition()` ejecuta autenticación del actor, autoridad, capacidad, control de versión, evaluación de invariantes, ejecución en borrador aislado, evidencia causal, persistencia, replicación y commit.

### Por qué existe y qué preserva
La entidad no puede ser modificada directamente. La propuesta no es autoridad: es una solicitud que puede rechazarse. El orden evita exponer un estado confirmado antes de validar su legitimidad.

### Propiedad emergente e integración
La serialización local por entidad ofrece versiones lineales y evidencia encadenada dentro de un runtime. El motor integra Identity, Authority, Capability, Memory e History con adaptadores explícitos. Persistencia y replicación son interfaces, no garantías mágicas de consenso. Si persistir tiene éxito y replicar falla, los adaptadores distribuidos deben reconciliar mediante idempotencia/outbox; la memoria local no se confirma.

## EN

### What it does
It is the sole mutation gate. `RequestTransition()` performs actor authentication, authority, capability, version checking, invariant evaluation, isolated-draft execution, causal evidence generation, persistence, replication, and commit.

### Why it exists and what it preserves
An entity cannot be modified directly. A proposal is not authority: it is a request that may be rejected. The ordering prevents exposing confirmed state before its legitimacy is validated.

### Emergent property and integration
Per-entity local serialization provides linear versions and chained evidence within one runtime. The engine integrates Identity, Authority, Capability, Memory, and History with explicit adapters. Persistence and replication are interfaces, not magical consensus guarantees. If persistence succeeds and replication fails, distributed adapters must reconcile through idempotency/outbox; local memory is not committed.
