# Arquitectura de PrismaTec PER / PrismaTec PER Architecture

## ES — Arquitectura actual

PER usa una arquitectura por responsabilidades, organizada por dominio y orientada a features. La entidad es propietaria de su identidad, memoria activa, autoridad, invariantes e historia. La infraestructura se conecta mediante contratos explícitos; los proveedores no crean identidad ni autoridad.

### Flujo de transición

```text
RequestTransition
  -> autenticación / autoridad / capacidad / versión
  -> borrador aislado + invariantes
  -> Record + evidencia causal
  -> PersistenceStore
       -> Record CID block
       -> Outbox envelope CID block
       -> Commit manifest CID block
       -> pins + índices + entity head
  -> batch atómico
  -> actualización de memoria activa
  -> OutboxDispatcher (asíncrono, at-least-once)
```

### Mapa de responsabilidades

| Área | Responsabilidad |
|---|---|
| runtime/entity.go, transition.go | Entidad y única ruta de mutación |
| runtime/identity.go, authority.go, capability.go | Identidad, custodia, autenticación y permisos |
| runtime/memory.go, evidence.go | Snapshot, evidencia causal y registros |
| runtime/ipfs_store.go | Bloques CID, commits, recuperación y Outbox nativo |
| runtime/cloudflare_datastore.go | Adaptador remoto key/value sobre Worker SQLite DO |
| runtime/mirrored_datastore.go | Cloudflare autoridad + Pebble réplica |
| runtime/outbox.go | Contratos y dispatcher de entrega |
| cmd/per-local-ipfs-node/ | Nodo Go/libp2p ejecutable |
| cloudflare-do/ | Worker HTTP y Durable Object SQLite |
| docs/ | Especificaciones, teoría, protocolos y resultados de experimentos |

Los nombres describen responsabilidades; la lista exacta de archivos puede evolucionar. Consultar el árbol del repositorio para la implementación vigente.

### Almacenamiento no es red

Pebble persiste localmente. Cloudflare DO SQLite persiste remotamente mediante HTTP. El nodo Go/libp2p mantiene la identidad PeerID, conexiones, DHT y transferencia de bloques. El Worker Cloudflare no ejecuta el nodo Go, Bitswap, Kademlia ni consenso.

Los modos de persistencia de entidades y de DHT son independientes. Ambos usan Pebble por defecto; Cloudflare y mirror requieren selección explícita. Mirror no ofrece una transacción distribuida entre ambos proveedores.

### Coste de almacenamiento

Cada transición actual guarda el Record como bloque y también incluye el Record dentro del envelope Outbox, por lo que hay duplicación serializada. El manifiesto, pins, índices y estados versionados del Outbox añaden metadatos. Los bloques quedan fijados y no existe garbage collection implementado. Ver docs/STORAGE_AUDIT.md.

### Garantías y límites

- La transición solo se confirma después de persistencia satisfactoria.
- El batch nativo usa Pebble Sync.
- La recuperación valida CID, cadena de commits, versiones y evidencia.
- La entrega Outbox es al menos una vez, no exactamente una vez.
- La replicación y la DHT no son consenso.
- La firma PeerID demuestra control de identidad de transporte, no autorización de custodia.
- El modo mirror puede confirmar remotamente y fallar al escribir la réplica local.
- No hay GC de bloques, compactación semántica de historia ni reconciliación automática completa de réplica.

## EN — Current architecture

PER uses a responsibility-based, domain-oriented, feature-first architecture. The entity owns its identity, active memory, authority, invariants and history. Infrastructure connects through explicit contracts; providers do not create identity or authority.

### Transition flow

```text
RequestTransition
  -> authentication / authority / capability / version
  -> isolated draft + invariants
  -> Record + causal evidence
  -> PersistenceStore
       -> Record CID block
       -> Outbox envelope CID block
       -> Commit manifest CID block
       -> pins + indexes + entity head
  -> atomic batch
  -> active-memory update
  -> OutboxDispatcher (asynchronous, at-least-once)
```

### Responsibility map

| Area | Responsibility |
|---|---|
| runtime/entity.go, transition.go | Entity and sole mutation path |
| runtime/identity.go, authority.go, capability.go | Identity, custody, authentication, permissions |
| runtime/memory.go, evidence.go | Snapshot, causal evidence, records |
| runtime/ipfs_store.go | CID blocks, commits, recovery and native Outbox |
| runtime/cloudflare_datastore.go | Remote key/value adapter over Worker SQLite DO |
| runtime/mirrored_datastore.go | Cloudflare authority + Pebble replica |
| runtime/outbox.go | Delivery contracts and dispatcher |
| cmd/per-local-ipfs-node/ | Executable Go/libp2p node |
| cloudflare-do/ | HTTP Worker and SQLite Durable Object |
| docs/ | Specifications, theory, protocols and experiment results |

### Storage is not networking

Pebble provides local persistence. Cloudflare DO SQLite provides remote persistence over HTTP. The Go/libp2p node owns PeerID, connections, DHT and block transfer. The Cloudflare Worker does not run Go, Bitswap, Kademlia or consensus.

Entity and DHT persistence modes are independent. Both default to Pebble; Cloudflare and mirror require explicit selection. Mirror is not a distributed transaction.

### Storage overhead and limits

Each transition currently stores the Record as a block and also embeds the Record in the Outbox envelope. The commit manifest, pins, indexes and immutable Outbox state versions add overhead. Blocks remain pinned and garbage collection is not implemented. See docs/STORAGE_AUDIT.md.

The runtime has no consensus, exactly-once delivery, block garbage collection, semantic history compaction or complete automatic mirror-reconciliation protocol.
