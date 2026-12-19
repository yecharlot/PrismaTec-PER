# PrismaTec PER

**PrismaTec PER — Persistent Entity Runtime** formaliza la continuidad de autoridad: procesos, aplicaciones y nodos pueden ser temporales; la entidad persiste como unidad de evolución.

**PrismaTec PER — Persistent Entity Runtime** formalizes continuity of authority: processes, applications, and nodes may be temporary; the entity persists as the unit of evolution.

## Principio / Principle

Toda mutación confirmada pasa por RequestTransition(). La entidad autentica al actor, verifica autoridad, capacidad, versión e invariantes, ejecuta sobre un borrador aislado, produce evidencia causal, solicita persistencia y solo entonces confirma el nuevo estado en memoria.

Every committed mutation passes through RequestTransition(). The entity authenticates the actor, checks authority, capability, version and invariants, executes against an isolated draft, creates causal evidence, requests persistence, and only then updates active memory.

## Identidad / Identity

- RootCID: identidad conceptual estable de la entidad.
- NodeID: custodio actual.
- PeerID: identidad de transporte libp2p.
- Version: secuencia causal de evolución.
- ContentCID: CIDv1/raw/SHA-256 de un bloque inmutable.
- CommitCID: CID del manifiesto que enlaza el bloque de registro, el envelope Outbox y el commit anterior.

RootCID, Version, ContentCID y CommitCID no son intercambiables.

## Persistencia: qué se guarda

Con IPFSStore, cada transición aceptada persiste en un batch atómico el Record, el envelope Outbox, el manifiesto de commit, los pins, índices y la cabeza de la entidad. Actualmente el Outbox incluye otra copia serializada del Record. Los cambios de lease, retry y ack crean bloques de estado inmutables adicionales. Los bloques permanecen fijados y no hay garbage collection implementado.

La persistencia nativa usa Pebble sincronizado. Cloudflare Durable Objects + SQLite es un almacén remoto key/value; el Worker no ejecuta Go ni libp2p. Mirror usa Cloudflare como autoridad y Pebble como réplica local, sin transacción distribuida. El almacén DHT tiene selector independiente y usa Pebble por defecto.

Auditoría, inventario, mediciones y límites: [docs/STORAGE_AUDIT.md](docs/STORAGE_AUDIT.md). Detalle: [docs/IPFS_CONTENT_STORAGE.md](docs/IPFS_CONTENT_STORAGE.md), [docs/DISTRIBUTED_OUTBOX.md](docs/DISTRIBUTED_OUTBOX.md), [docs/PERSISTENCE_ADAPTERS.md](docs/PERSISTENCE_ADAPTERS.md).

## Red y recuperación

El nodo Go/libp2p ejecuta el proceso de red; Cloudflare solo ofrece persistencia HTTP/SQLite. DHT, mDNS, Bitswap y sincronización son componentes separados. Un anuncio DHT no demuestra por sí solo que un nodo sea alcanzable desde Internet. La prueba de dos procesos realizada en una misma laptop no equivale a validación WAN entre máquinas físicas.

## Experimentos

El experimento funcional verifica recuperación local de estado, versión, RootCID e historia tras cerrar y reabrir el almacén. Las pruebas de inyección cubren límites controlados de transición y reinicios; no simulan corte eléctrico, corrupción de medio ni kill arbitrario del proceso.

El benchmark compara 33 actualizaciones lógicas en dos modelos distintos: snapshot atómico final frente a historia PER completa. disk-B/op mide longitud de archivos retenidos después de cerrar el almacén, no bloques físicos ni write amplification. El smoke de una iteración no es evidencia estadística. La campaña de 30 muestras está definida, pero debe ejecutarse antes de publicar conclusiones. Ver [docs/PERSISTENCE_RECOVERY_EXPERIMENT.md](docs/PERSISTENCE_RECOVERY_EXPERIMENT.md) y [docs/PER_BENCHMARK_PROTOCOL.md](docs/PER_BENCHMARK_PROTOCOL.md).

## Desarrollo

Requiere Go 1.26 o posterior.

```sh
go test ./...
go test -race ./...
go vet ./...
```

## Documentación principal

- [Arquitectura](docs/ARCHITECTURE.md)
- [Auditoría de almacenamiento](docs/STORAGE_AUDIT.md)
- [Adaptadores de persistencia](docs/PERSISTENCE_ADAPTERS.md)
- [Almacenamiento CID](docs/IPFS_CONTENT_STORAGE.md)
- [Outbox](docs/DISTRIBUTED_OUTBOX.md)
- [Experimento de recuperación](docs/PERSISTENCE_RECOVERY_EXPERIMENT.md)
- [Protocolo de benchmarks](docs/PER_BENCHMARK_PROTOCOL.md)
- [Nodo laptop](docs/LOCAL_LAPTOP_NODE.md)
- [Despliegue de nodo en VPS Ubuntu](docs/VPS_DEPLOYMENT.md)
- [Panel de gestión, MCP y control LispAI](docs/PER_NODE_CONTROL_PLANE.md)
- [Cloudflare Durable Objects](docs/CLOUDFLARE_DURABLE_OBJECTS.md)
- [Backup y restauración](docs/BACKUP-RESTORE.md)
