# Modelo de Memoria / Memory Model

## ES

Memory es el estado actual que una entidad necesita para decidir y continuar. History conserva evidencia de cómo llegó a ese estado. Son conceptos relacionados, no intercambiables: una entidad puede mantener memoria compacta y una historia auditable según su política.

El runtime devuelve snapshots defensivos y ejecuta cambios sobre copias de trabajo. Persistencia recibe un Record con identidad, snapshot y evidencia. Recuperación desde almacenamiento durable queda a cargo del adaptador y deberá validar integridad, versión e identidad antes de reconstruir una entidad.

La memoria de referencia es local y temporal hasta que un Persister durable se integre. No debe anunciarse como almacenamiento persistente por defecto.

## EN

Memory is the current state an entity needs to decide and continue. History preserves evidence of how it reached that state. They are related concepts, not interchangeable: an entity may keep compact memory and auditable history according to policy.

The runtime returns defensive snapshots and executes changes on working copies. Persistence receives a Record containing identity, snapshot, and evidence. Recovery from durable storage belongs to the adapter, which must validate integrity, version, and identity before reconstructing an entity.

Reference memory is local and temporary until a durable Persister is integrated. It must not be advertised as persistent storage by default.
