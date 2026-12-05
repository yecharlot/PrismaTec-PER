# PrismaTec PER

**PrismaTec PER — Persistent Entity Runtime** es la formalización de la continuidad de autoridad: procesos, aplicaciones y nodos pueden ser temporales; la entidad persiste como unidad soberana de evolución.

**PrismaTec PER — Persistent Entity Runtime** formalizes continuity of authority: processes, applications, and nodes may be temporary; the entity persists as the sovereign unit of evolution.

## Principio / Principle

Toda mutación pasa por `RequestTransition()`. La entidad autentica al actor, verifica autoridad y capacidad, evalúa invariantes, ejecuta sobre un borrador aislado, produce evidencia causal, solicita persistencia y replicación, y solo entonces confirma el nuevo estado en memoria. No se exponen escrituras directas al estado confirmado.

Every mutation passes through `RequestTransition()`. The entity authenticates the actor, checks authority and capability, evaluates invariants, executes against an isolated draft, produces causal evidence, requests persistence and replication, and only then commits the new in-memory state. Confirmed state has no direct-write API.

## Arquitectura: claridad antes que ceremonia / Architecture: clarity before ceremony

PER utiliza una estructura por responsabilidades en el núcleo y feature-first en los dominios. Los archivos del paquete `runtime` se separan por concepto para que el flujo sea fácil de encontrar y revisar, sin fragmentar la implementación en capas innecesarias. Los dominios mantienen juntas sus entidades, reglas e invariantes; servicios coordinan y las entidades deciden.

PER uses a responsibility-based core and feature-first domains. Runtime files are separated by concept for reviewability without unnecessary layers. Domains keep entities, rules, and invariants together; services coordinate while entities decide.

Consulta [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) para el mapa y las convenciones del repositorio.

## Modelo / Model

- `RootCID`: identidad conceptual persistente.
- `NodeID`: custodio actual.
- `PeerID`: identidad de transporte.
- Una entidad reúne identidad, memoria, historia, autoridad, capacidades e invariantes.
- Mind decide; Gene ejecuta; Pulse interactúa; Memory conserva continuidad; Capability delimita autoridad. Son capacidades internas, no servicios soberanos separados.

- `RootCID`: persistent conceptual identity.
- `NodeID`: current custodian.
- `PeerID`: transport identity.
- An entity unites identity, memory, history, authority, capabilities, and invariants.
- Mind decides; Gene executes; Pulse interacts; Memory preserves continuity; Capability bounds authority. These are internal capabilities, not separate sovereign services.

## Desarrollo / Development

Requiere Go 1.22 o posterior. Ejecuta `go test ./...` para validar paquetes. Los adaptadores de autenticación, persistencia y replicación de producción deben implementarse explícitamente.

Requires Go 1.22 or later. Run `go test ./...` to validate packages. Production authentication, persistence, and replication adapters must be implemented explicitly.

## Persistencia, recuperación y replicación / Persistence, Recovery, and Replication

El runtime incluye un journal local durable `FileStore`, génesis, recuperación validada, gobernanza de concesiones, y un contrato de transferencia de custodia. La extensión `FileOutboxReplicator` registra entregas pendientes de forma durable y `RecoverEntity` reconstruye el outbox desde la historia local después de un reinicio.

The runtime includes a durable local `FileStore` journal, genesis, validated recovery, grant governance, and a custody-transfer contract. The `FileOutboxReplicator` extension durably records pending deliveries, and `RecoverEntity` rebuilds the outbox from local history after restart.

El runtime incluye un adaptador HTTP(S) de replicación con firma Ed25519 por NodeID y un receptor que valida continuidad causal antes de persistir en un journal independiente. `HTTPHistorySynchronizer` permite recuperar un sufijo de historia desde un snapshot completo firmado, rechazando prefijos divergentes. Journal, outbox y reservas de custodia usan bloqueos del kernel para exclusión entre procesos en el mismo host; el kernel los libera tras una caída. El outbox conserva entrega **at-least-once** y el receptor deduplica por RootCID + TransitionID. Esto no incorpora consenso, multi-writer, HA ni coordinación de locks entre hosts; los locks requieren un filesystem local compatible. Consulta [docs/HTTP_REPLICATION.md](docs/HTTP_REPLICATION.md), [docs/PERSISTENCE_AND_RECOVERY.md](docs/PERSISTENCE_AND_RECOVERY.md) y [docs/REPLICATION_OUTBOX.md](docs/REPLICATION_OUTBOX.md).

The runtime includes an HTTP(S) replication adapter with Ed25519 signatures per NodeID and a receiver that validates causal continuity before persisting to an independent journal. `HTTPHistorySynchronizer` restores a missing history suffix from a signed complete snapshot and rejects divergent prefixes. The journal, outbox, and custody reservations use kernel locks for same-host process exclusion; the kernel releases them after a crash. The outbox retains **at-least-once** delivery and the receiver deduplicates by RootCID + TransitionID. This does not provide consensus, multi-writer, HA, or cross-host lock coordination; locks require a compatible local filesystem. See [docs/HTTP_REPLICATION.md](docs/HTTP_REPLICATION.md), [docs/PERSISTENCE_AND_RECOVERY.md](docs/PERSISTENCE_AND_RECOVERY.md), and [docs/REPLICATION_OUTBOX.md](docs/REPLICATION_OUTBOX.md).

## Contenido versionado y LISPAI / Versioned Content and LISPAI

Cada versión confirmada puede vincular un Content Manifest CID sin cambiar el RootCID estable. Los bloques se almacenan de forma inmutable y se verifican por CID; la implementación actual FileContentStore es local, no una red IPFS. LISPAI incorpora macros acotados, módulos con exportaciones explícitas, mapas/records tipados y conversión JSON; puede leer contenido textual versionado, cargar programas y módulos simbólicos y proponer cambios de contenido. Todas las propuestas siguen sujetas a autoridad, invariantes y RequestTransition(). La replicación HTTP actual transporta referencias a manifiestos, no los bloques de contenido.

Each committed version can reference a Content Manifest CID without changing the stable RootCID. Blocks are stored immutably and verified by CID; FileContentStore is local, not an IPFS network; blocks are distributed between nodes over HTTP(S) with Ed25519 signatures before the record is committed, and history synchronization fetches missing blocks; the durable outbox can retry content delivery after an outage and restart. LISPAI includes bounded macros, modules with explicit exports, typed maps/records, and JSON conversion; it can read versioned text content, load symbolic programs/modules, and propose content changes. Every proposal remains subject to authority, invariants, and RequestTransition(). Current HTTP replication transports manifest references, not content blocks.

Consulta [docs/CONTENT_MANIFESTS.md](docs/CONTENT_MANIFESTS.md) y [docs/LISPAI_SYMBOLIC_RUNTIME.md](docs/LISPAI_SYMBOLIC_RUNTIME.md) para el alcance y los límites.
See [docs/CONTENT_MANIFESTS.md](docs/CONTENT_MANIFESTS.md) and [docs/LISPAI_SYMBOLIC_RUNTIME.md](docs/LISPAI_SYMBOLIC_RUNTIME.md) for scope and limitations.

## Documentación / Documentation

Consulta los documentos en [docs/](docs/): manifiesto, teoría, modelos de entidad, autoridad, memoria, capacidades, evolución, gobernanza, replicación, identidades, herencias de PrismaTEC-Core y AlsetOS, y el experimento Smart-WMS. Cada documento es bilingüe. La campaña de límites de escritura y recuperación tras crash está documentada en [APPEND_CRASH_BOUNDARY_TESTS.md](docs/APPEND_CRASH_BOUNDARY_TESTS.md).
The append-boundary and process-crash test campaign is documented in [APPEND_CRASH_BOUNDARY_TESTS.md](docs/APPEND_CRASH_BOUNDARY_TESTS.md).
