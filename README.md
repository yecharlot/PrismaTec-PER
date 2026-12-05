# PrismaTec PER

**PrismaTec PER — Persistent Entity Runtime** es la formalización de la continuidad de autoridad: procesos, aplicaciones y nodos pueden ser temporales; la entidad persiste como unidad soberana de evolución.

**PrismaTec PER — Persistent Entity Runtime** formalizes continuity of authority: processes, applications, and nodes may be temporary; the entity persists as the sovereign unit of evolution.

## Principio / Principle

Toda mutación pasa por `RequestTransition()`. La entidad autentica al actor, verifica autoridad y capacidad, evalúa invariantes, ejecuta sobre un borrador aislado, produce evidencia causal, solicita persistencia y replicación, y solo entonces confirma el nuevo estado en memoria. No se exponen escrituras directas al estado confirmado.

Every mutation passes through `RequestTransition()`. The entity authenticates the actor, checks authority and capability, evaluates invariants, executes against an isolated draft, produces causal evidence, requests persistence and replication, and only then commits the new in-memory state. Confirmed state has no direct-write API.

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

## Estructura / Structure

`runtime/` contiene el núcleo Go y el Transition Engine. `examples/smart-wms/` presenta el experimento de validación. `docs/` formaliza teoría, arquitectura y herencias en español e inglés.

`runtime/` contains the Go core and Transition Engine. `examples/smart-wms/` presents the validation experiment. `docs/` formalizes theory, architecture, and heritage in Spanish and English.

## Desarrollo / Development

Requiere Go 1.22 o posterior. Ejecuta `go test ./...` para validar los paquetes. Los adaptadores de autenticación, persistencia y replicación de producción deben implementarse explícitamente; las implementaciones locales de ejemplo no sustituyen almacenamiento durable ni consenso.

Requires Go 1.22 or later. Run `go test ./...` to validate packages. Production authentication, persistence, and replication adapters must be implemented explicitly; local example implementations are not substitutes for durable storage or consensus.

## Documentación / Documentation

Consulta los documentos en [`docs/`](docs/): manifiesto, teoría, modelos de entidad, autoridad, memoria, capacidades, evolución, gobernanza, replicación, identidades y herencias de PrismaTEC-Core y AlsetOS, además del experimento Smart-WMS. Cada documento es bilingüe.
