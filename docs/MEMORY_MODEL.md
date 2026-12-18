# Modelo de Memoria / Memory Model

## ES

Memory es el estado actual que una entidad necesita para decidir y continuar. History conserva evidencia causal de cómo llegó a ese estado. Son conceptos relacionados, no intercambiables: la memoria activa puede ser compacta, mientras la historia mantiene los registros de evolución.

Cada transición aceptada genera un Record con identidad, snapshot completo de memoria y evidencia causal. Con IPFSStore, el Record, el envelope Outbox, el manifiesto de commit, pins, índices y la nueva cabeza se guardan en un batch atómico. Actualmente el Record también se serializa dentro del envelope Outbox, generando una copia adicional. Los cambios de lease, retry y ack crean bloques de estado inmutables adicionales.

RecoverEntity reconstruye memoria e historia desde la cadena de commits. Verifica CIDs, continuidad de versiones, hashes de estado y evidencia, y las invariantes configuradas. No equivale a consenso ni resuelve historias concurrentes.

La memoria activa no tiene por qué ser igual al tamaño de la historia persistida. El coste actual aumenta con las transiciones y con los cambios del Outbox. Los bloques fijados no se recolectan automáticamente: no existe aún una política de garbage collection o compactación semántica. Consultar docs/STORAGE_AUDIT.md.

La persistencia durable no es automática para toda entidad: la aplicación debe configurar explícitamente un proveedor compatible. Pebble es el backend local predeterminado. Cloudflare y mirror requieren selección explícita; el almacén DHT tiene selector independiente.

## EN

Memory is the current state an entity needs to decide and continue. History preserves evidence of how it reached that state. They are related but not interchangeable: active memory can be compact while history retains evolution records.

Each accepted transition creates a Record containing identity, the complete memory snapshot and causal evidence. With IPFSStore, the Record, Outbox envelope, commit manifest, pins, indexes and new head are stored in one atomic batch. The Record is currently serialized inside the Outbox envelope as well, creating an additional copy. Lease, retry and acknowledgement changes create additional immutable state blocks.

RecoverEntity reconstructs memory and history from the commit chain. It verifies CIDs, version continuity, state/evidence hashes and configured invariants. It is not consensus and does not resolve concurrent histories.

Active memory size is not the same as persisted history size. Current storage grows with transitions and Outbox state changes. Pinned blocks are not automatically collected: semantic compaction and garbage collection are not implemented. See docs/STORAGE_AUDIT.md.

Durable persistence is not automatic for every entity: applications must explicitly configure a compatible provider. Pebble is the default local backend. Cloudflare and mirror require explicit selection; the DHT store has an independent selector.
