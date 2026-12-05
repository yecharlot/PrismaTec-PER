# PrismaTec PER

**PrismaTec PER — Persistent Entity Runtime** es la formalización de la continuidad de autoridad: procesos, aplicaciones y nodos pueden ser temporales; la entidad persiste como unidad soberana de evolución.

**PrismaTec PER — Persistent Entity Runtime** formalizes continuity of authority: processes, applications, and nodes may be temporary; the entity persists as the sovereign unit of evolution.

## Principio / Principle

Toda mutación pasa por `RequestTransition()`. La entidad autentica al actor, verifica autoridad y capacidad, evalúa invariantes, ejecuta sobre un borrador aislado, produce evidencia causal, solicita persistencia y replicación, y solo entonces confirma el nuevo estado en memoria. No se exponen escrituras directas al estado confirmado.

Every mutation passes through `RequestTransition()`. The entity authenticates the actor, checks authority and capability, evaluates invariants, executes against an isolated draft, produces causal evidence, requests persistence and replication, and only then commits the new in-memory state. Confirmed state has no direct-write API.

## Arquitectura: claridad antes que ceremonia / Architecture: clarity before ceremony

PER utiliza una estructura por responsabilidades en el núcleo y feature-first en los dominios. Los archivos del paquete `runtime` se separan por concepto para que el flujo sea fácil de encontrar y revisar, sin fragmentar la implementación en capas innecesarias. Los dominios mantienen juntas sus entidades, reglas e invariantes; la infraestructura se conecta mediante puertos explícitos.

PER uses a responsibility-based core and feature-first domain structure. `runtime` files are separated by concept so the flow is easy to find and review, without fragmenting the implementation into unnecessary layers. Domains keep their entities, rules, and invariants together; infrastructure connects through explicit ports.

Consulta [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) para el mapa y las convenciones del repositorio.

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

Requiere Go 1.22 o posterior. Ejecuta `go test ./...` para validar paquetes. Los adaptadores de autenticación, persistencia y replicación de producción deben implementarse explícitamente; las implementaciones locales de ejemplo no sustituyen almacenamiento durable ni consenso.

Requires Go 1.22 or later. Run `go test ./...` to validate packages. Production authentication, persistence, and replication adapters must be implemented explicitly; local example implementations are not substitutes for durable storage or consensus.

## Persistencia y recuperación / Persistence and recovery

El runtime incluye un journal local durable `FileStore`, registro de génesis, recuperación validada y gobernanza de concesiones mediante transiciones `GrantCapability` y `RevokeCapability`. La autoridad vigente se reconstruye desde la historia. Esta implementación demuestra recuperación entre procesos sobre un journal compartido y un contrato verificable de transferencia de custodia entre NodeID. No demuestra consenso distribuido ni interoperabilidad de red del protocolo de aceptación. Consulta [Persistencia y recuperación](docs/PERSISTENCE_AND_RECOVERY.md) para el contrato y sus límites.

The runtime includes a durable local `FileStore` journal, genesis records, validated recovery, and governed grants through `GrantCapability` and `RevokeCapability` transitions. Current authority is reconstructed from history. This implementation demonstrates process replacement over a shared journal and a verifiable NodeID custody-transfer contract. It does not demonstrate distributed consensus or network interoperability of the acceptance protocol. See [Persistence and recovery](docs/PERSISTENCE_AND_RECOVERY.md) for the contract and limitations.

## Documentación / Documentation

Consulta los documentos en [`docs/`](docs/): manifiesto, teoría, modelos de entidad, autoridad, memoria, capacidades, evolución, gobernanza, replicación, identidades y herencias de PrismaTEC-Core y AlsetOS, además del experimento Smart-WMS. Cada documento es bilingüe.
