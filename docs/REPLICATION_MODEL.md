# Modelo de Replicación / Replication Model

## ES

Replicación distribuye evidencia y memoria entre custodios o réplicas; no decide por sí sola quién tiene autoridad. `RootCID` identifica la continuidad conceptual; `NodeID` representa la custodia actual y `PeerID` la identidad de transporte. Estos identificadores no son intercambiables.

El flujo implementado separa el commit local de la distribución remota:

1. `RequestTransition()` autentica al actor, comprueba autoridad y versión esperada, ejecuta sobre un borrador aislado, evalúa invariantes y produce evidencia causal.
2. `IPFSStore.PersistWithOutbox()` persiste el registro, el mensaje outbox, el manifiesto de commit y el nuevo puntero de cabeza en un único batch atómico de Pebble.
3. Solo después de que la persistencia devuelve éxito, la entidad actualiza su memoria activa.
4. `OutboxDispatcher` reclama mensajes pendientes mediante leases y distribuye de forma asíncrona. La entrega es al menos una vez; los consumidores deben deduplicar por ID estable del mensaje o hash de evidencia.

La sincronización completa de entidades utiliza `EntitySync`: descubre proveedores mediante la interfaz `routing.ContentRouting`, recupera manifiesto y DAG de commits, registros y outbox, verifica la cadena y solo entonces instala la nueva cabeza mediante un batch local. `PeerBlockExchange` transfiere bloques por un protocolo libp2p propio y verifica su CID antes de almacenarlos.

La aplicación anfitriona conserva la propiedad del host libp2p y de la implementación/configuración de `ContentRouting` (por ejemplo, Kademlia). Las pruebas existentes de sincronización usan routing determinista de prueba; no demuestran todavía bootstrap y descubrimiento en una DHT Kademlia real.

CID demuestra integridad de bytes, no autenticidad del custodio. En esta fase los manifiestos de entidad no llevan todavía firma de custodia. No se implementan consenso, elección de líder, resolución de forks, orden global ni autoridad concurrente. La meta es continuidad verificable entre almacenes independientes, no una garantía de consenso distribuido.

## EN

Replication distributes evidence and memory among custodians or replicas; it does not decide who has authority. `RootCID` identifies conceptual continuity; `NodeID` represents current custody and `PeerID` represents transport identity. These identifiers are not interchangeable.

The implemented flow separates the local commit from remote distribution:

1. `RequestTransition()` authenticates the actor, checks authority and expected version, executes against an isolated draft, evaluates invariants, and creates causal evidence.
2. `IPFSStore.PersistWithOutbox()` persists the record, outbox message, commit manifest, and new head pointer in one atomic Pebble batch.
3. Only after persistence succeeds does the entity update its active memory.
4. `OutboxDispatcher` claims pending messages through leases and distributes them asynchronously. Delivery is at least once; consumers must deduplicate by stable message ID or evidence hash.

Complete entity synchronization uses `EntitySync`: it discovers providers through the `routing.ContentRouting` interface, retrieves the manifest and commit/record/outbox DAG, verifies the chain, and only then installs the new head through a local batch. `PeerBlockExchange` transfers blocks over a custom libp2p protocol and verifies each CID before storage.

The host application retains ownership of the libp2p host and the implementation/configuration of `ContentRouting` (for example, Kademlia). Existing entity-sync tests use deterministic test routing; they do not yet demonstrate bootstrap and discovery on a real Kademlia DHT.

A CID proves byte integrity, not custodian authenticity. At this phase, entity manifests are not yet custody-signed. Consensus, leader election, fork resolution, global ordering, and concurrent authority are not implemented. The goal is verifiable continuity across independent stores, not a distributed-consensus guarantee.
