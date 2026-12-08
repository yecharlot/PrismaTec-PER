# Modelo de Memoria / Memory Model

## ES

Memory es el estado actual que una entidad necesita para decidir y continuar. History conserva evidencia causal de cómo llegó a ese estado. Son conceptos relacionados, no intercambiables: una entidad puede mantener memoria compacta y una historia auditable según su política.

La entidad mantiene su memoria activa en el proceso y solo la modifica mediante `RequestTransition()`. Cada transición aceptada genera un `Record` que contiene identidad, snapshot y evidencia. Cuando se configura `IPFSStore` como persister, el registro, el mensaje outbox, el manifiesto de commit y el nuevo puntero de cabeza se guardan mediante un único batch atómico de Pebble, usando bloques inmutables CIDv1/raw/SHA-256.

La persistencia durable está implementada, pero no debe confundirse con una propiedad automática de cualquier instancia: el despliegue debe configurar explícitamente `IPFSStore` y mantener su directorio bajo custodia de un único proceso. Los nodos independientes utilizan almacenes locales separados.

`RecoverEntity()` reconstruye memoria e historia desde los registros recuperados. Antes de aceptar el estado, el runtime verifica los CID, la continuidad de versiones, los hashes de estado y evidencia y las invariantes configuradas. La recuperación no convierte por sí sola la replicación en consenso ni resuelve historias concurrentes.

## EN

Memory is the current state an entity needs to decide and continue. History preserves causal evidence of how it reached that state. They are related concepts, not interchangeable: an entity may keep compact memory and an auditable history according to its policy.

The entity keeps its active memory in the process and changes it only through `RequestTransition()`. Each accepted transition creates a `Record` containing identity, snapshot, and evidence. When `IPFSStore` is configured as the persister, the record, outbox message, commit manifest, and new head pointer are stored in one atomic Pebble batch using immutable CIDv1/raw/SHA-256 blocks.

Durable persistence is implemented, but it must not be mistaken for an automatic property of every instance: deployments must explicitly configure `IPFSStore` and keep its directory under the custody of a single process. Independent nodes use separate local stores.

`RecoverEntity()` reconstructs memory and history from recovered records. Before accepting the state, the runtime verifies CIDs, version continuity, state and evidence hashes, and configured invariants. Recovery does not by itself turn replication into consensus or resolve concurrent histories.
