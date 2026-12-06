# Modelo de Replicación / Replication Model

## ES

La replicación distribuye evidencia y memoria entre custodios o réplicas; no decide por sí sola quién tiene autoridad. `RootCID` identifica la continuidad conceptual; `NodeID` representa la custodia actual y `PeerID` la identidad de transporte. Estos identificadores no son intercambiables.

El flujo implementado separa el commit local de la distribución remota:

1. `RequestTransition()` autentica al actor, comprueba autoridad y versión esperada, ejecuta sobre un borrador aislado, evalúa invariantes y produce evidencia causal.
2. `IPFSStore.PersistWithOutbox()` persiste el registro, el mensaje outbox, el manifiesto de commit y el nuevo puntero de cabeza en un único batch atómico de Pebble.
3. Solo después de que la persistencia devuelve éxito, la entidad actualiza su memoria activa.
4. `OutboxDispatcher` reclama mensajes pendientes mediante leases y distribuye de forma asíncrona. La entrega es al menos una vez; los consumidores deben deduplicar por ID estable del mensaje o hash de evidencia.

La sincronización completa utiliza `EntitySync`: recupera un manifiesto de entidad firmado y el DAG de commits, registros y outbox; verifica firma, identidad del proveedor, CID y continuidad causal; aplica la política `CustodyAuthorizer` cuando se construye con `NewEntitySyncWithCustodyAuthorizer`; y solo entonces instala la nueva cabeza mediante un batch local. El constructor heredado `NewEntitySync` conserva compatibilidad, pero no aplica autorización de custodia.

`PeerBlockExchange` transfiere bloques por un protocolo libp2p propio y verifica su CID antes de almacenarlos. La capa de descubrimiento puede usar `PeerDiscovery`: mDNS propio para nodos PER en la misma LAN o direcciones estáticas configuradas para Internet, VPN y redes administradas. Kademlia sigue siendo un adaptador opcional; PER no depende de una DHT pública ni de una red de terceros.

Descubrimiento y alcanzabilidad son propiedades distintas. Para conectar nodos a través de Internet se necesita una multiaddress alcanzable, port forwarding, VPN/red privada o relay configurado por los operadores. Esta implementación no afirma resolver automáticamente NAT restrictivo ni coordinar relays.

CID demuestra integridad de bytes, no autoridad ni confianza. La firma de manifiesto autentica al peer que lo emitió; la política de custodia decide si ese peer está autorizado para representar el RootCID. No se implementan consenso, elección de líder, resolución automática de forks, orden global ni autoridad concurrente. La meta es continuidad verificable entre almacenes independientes, no una garantía de consenso distribuido.

Las pruebas automatizadas cubren hosts libp2p independientes con direcciones explícitas y sin DHT, además de mDNS cuando el entorno permite multicast. No sustituyen pruebas de despliegue en LAN físicas, redes separadas, NAT reales o Internet público.

## EN

Replication distributes evidence and memory among custodians or replicas; it does not decide who has authority. `RootCID` identifies conceptual continuity; `NodeID` represents current custody and `PeerID` represents transport identity. These identifiers are not interchangeable.

The implemented flow separates the local commit from remote distribution:

1. `RequestTransition()` authenticates the actor, checks authority and expected version, executes against an isolated draft, evaluates invariants, and creates causal evidence.
2. `IPFSStore.PersistWithOutbox()` persists the record, outbox message, commit manifest, and new head pointer in one atomic Pebble batch.
3. Only after persistence succeeds does the entity update its active memory.
4. `OutboxDispatcher` claims pending messages through leases and distributes them asynchronously. Delivery is at least once; consumers must deduplicate by stable message ID or evidence hash.

Complete synchronization uses `EntitySync`: it retrieves a signed entity manifest and the commit/record/outbox DAG; verifies the signature, provider identity, CIDs, and causal continuity; applies `CustodyAuthorizer` when constructed with `NewEntitySyncWithCustodyAuthorizer`; and only then installs the new head through a local batch. The legacy `NewEntitySync` constructor remains for compatibility but does not enforce custody authorization.

`PeerBlockExchange` transfers blocks over a custom libp2p protocol and verifies each CID before storage. Discovery can use PER's own `PeerDiscovery`: mDNS for PER nodes on the same LAN, or explicitly configured static peer addresses for Internet, VPN, and managed networks. Kademlia remains an optional adapter; PER does not depend on a public DHT or a third-party network.

Discovery and reachability are separate properties. Connecting nodes across the Internet requires a reachable multiaddress, port forwarding, a VPN/private network, or an operator-configured relay. This implementation does not claim automatic traversal of restrictive NATs or relay orchestration.

A CID proves byte integrity, not authority or trust. The manifest signature authenticates the peer that issued it; the custody policy decides whether that peer is authorized to represent the RootCID. Consensus, leader election, automatic fork resolution, global ordering, and concurrent authority are not implemented. The goal is verifiable continuity across independent stores, not a distributed-consensus guarantee.

Automated tests cover independent libp2p hosts with explicit addresses and no DHT, plus mDNS when the environment permits multicast. They do not replace deployment tests across physical LANs, separated networks, real NATs, or the public Internet.

## Eventos y reconciliación

`EntityEventBus` usa GossipSub sobre el host libp2p que ya posee la aplicación. `networkID` se transforma en un topic aislado por nombre y el router usa identificadores de protocolo propios de PER, separados del GossipSub público predeterminado; no es un secreto, una credencial ni una frontera de autorización. Los eventos de cabeza contienen únicamente `RootCID`, versión, CID de cabeza y hash de evidencia. Son avisos, no órdenes: el consumidor debe verificar y recuperar mediante `EntitySync` con `CustodyAuthorizer`. No se publican snapshots ni bloques privados.

Las revocaciones incluyen emisor, serial, fecha y firma Ed25519 del emisor. El receptor verifica esa firma y persiste el hecho antes de continuar; un peer intermedio puede retransmitirlo sin suplantar al emisor original. El índice de revocaciones firmadas se escribe en el mismo batch que el marcador local. Los marcadores locales heredados sin firma siguen siendo efectivos en ese almacén, pero no se retransmiten porque no existe prueba criptográfica de autoridad del emisor.

Antes de publicar, el bus espera a que exista al menos un peer suscrito al topic; esto evita confirmar el caso sin pares, pero no garantiza entrega. GossipSub no es una cola durable ni garantiza entrega a peers desconectados. `EntityEventBus` vuelve a anunciar periódicamente las revocaciones firmadas almacenadas localmente (intervalo de 30 segundos); así, un peer que se reconecta puede converger mientras otro custodio que conserva el hecho permanezca disponible en el mismo `networkID`. Si todos los custodios que conservan una revocación están fuera de línea, no existe garantía de propagación. Los avisos de cabeza tampoco se almacenan como una cola; la fuente autoritativa sigue siendo el manifiesto y la historia recuperables del almacén.

`EntityEventReplicator` conecta el bus con el ciclo durable de transiciones: envuelve un `Replicator` existente y, solo después de que este termina correctamente, obtiene la cabeza persistida y publica el aviso GossipSub. Puede pasarse como publisher a `NewOutboxDispatcher`. Si falla la publicación, el error vuelve al dispatcher y activa el reintento de la outbox; por ello la replicación subyacente debe ser idempotente y los consumidores deben tolerar avisos repetidos.

`EntityEventBus` no crea ni cierra el host ni el almacén; el llamador conserva su propiedad y debe cancelar/cerrar el bus durante el apagado. Esta capa no implementa consenso, orden global, gobernanza ni sincronización automática de entidades.

## Events and reconciliation

`EntityEventBus` uses the application's existing libp2p host and GossipSub. `networkID` is hashed into a topic namespace, and the router uses PER-specific protocol identifiers separated from the default public GossipSub network; it is not a secret, credential, or authorization boundary. Head events carry only `RootCID`, version, head CID, and evidence hash. They are hints, not commands: consumers must verify and recover through `EntitySync` with `CustodyAuthorizer`. Snapshots and private blocks are never published.

Revocations carry the issuer, serial, timestamp, and the issuer's Ed25519 signature. Receivers verify the signature and persist the fact before continuing; an intermediate peer can relay it without impersonating the original issuer. The signed revocation index is written in the same batch as the local denial marker. Legacy unsigned local markers remain effective in that store but are not relayed because they contain no cryptographic proof of issuer authority.

Before publishing, the bus waits for at least one peer subscribed to the topic; this avoids acknowledging the no-peer case but does not guarantee delivery. GossipSub is not a durable queue and does not guarantee delivery to disconnected peers. `EntityEventBus` periodically republishes locally stored signed revocations (30-second interval); a reconnecting peer can therefore converge while another custodian retaining the fact remains available in the same `networkID`. If every custodian retaining a revocation is offline, propagation is not guaranteed. Head hints are not stored as a queue either; the authoritative source remains the manifest and history recoverable from the store.

`EntityEventReplicator` connects the bus to the durable transition lifecycle: it wraps an existing `Replicator` and publishes a GossipSub hint only after that replicator succeeds, using the persisted entity head. It can be passed as the publisher to `NewOutboxDispatcher`. If event publication fails, the error returns to the dispatcher and triggers an outbox retry; therefore the underlying replication must be idempotent and consumers must tolerate repeated hints.

`EntityEventBus` neither creates nor closes the host or store; the caller retains ownership and must cancel/close the bus during shutdown. This layer does not implement consensus, global ordering, governance, or automatic entity synchronization.
