# Replicación HTTP y transferencia de custodia / HTTP Replication and Custody Handoff

## Replicación de registros / Record replication

PER conecta nodos con journals independientes mediante HTTP(S). El emisor firma cada registro con Ed25519; el receptor comprueba la clave fijada para el NodeID, la identidad, la secuencia causal, el estado, la autoridad y la continuidad de custodia. El receptor persiste el registro en su propio journal antes de responder.

PER connects nodes with independent journals over HTTP(S). The sender signs each record with Ed25519; the receiver validates the pinned NodeID key, identity, causal sequence, state, authority, and custody continuity. The receiver persists the record to its own journal before responding.

- Las claves públicas se provisionan explícitamente; no hay trust-on-first-use.
- HTTPS es obligatorio por defecto. HTTP plano requiere habilitación explícita y solo debe usarse en pruebas locales.
- Se rechazan redirecciones.
- Los registros se deduplican por RootCID + TransitionID y se comparan por contenido completo.
- El transporte es at-least-once; no representa consenso ni multi-writer.

Public keys are provisioned explicitly; there is no trust-on-first-use. HTTPS is required by default; plaintext HTTP is an explicit local-test option. Redirects are rejected. Records are deduplicated by RootCID + TransitionID and compared by full content. Delivery is at-least-once; it is not consensus or multi-writer replication.

## Transferencia criptográfica de custodia / Cryptographic custody handoff

El endpoint adicional \`/v1/custody/acceptance\` implementa la aceptación remota:

1. El custodio saliente envía una oferta firmada con su clave Ed25519.
2. El destino autentica al emisor y comprueba que su journal contiene el prefijo completo y válido hasta el hash, versión, estado y autoridad indicados.
3. El destino reserva durablemente el RootCID para esa oferta exacta y solo entonces firma la aceptación con su clave Ed25519.
4. El origen verifica la firma contra la clave pública fijada para el NodeID destino.
5. La aceptación queda incluida en la evidencia causal. Al replicarse la transición, el destino exige que coincida con su reserva durable antes de persistirla.
6. La recuperación de la entidad exige demostrar posesión de la clave privada asociada al NodeID que quedó como custodio actual. El custodio saliente puede recuperar en modo relay únicamente si usa un `DurableReconciler` (por ejemplo, `FileOutboxReplicator`); ese proceso queda permanentemente de solo lectura y solo sirve para completar la entrega pendiente.

The additional \`/v1/custody/acceptance\` endpoint implements remote acceptance:

1. The outgoing custodian sends an offer signed with its Ed25519 key.
2. The destination authenticates the sender and verifies that its journal contains the complete valid prefix through the offered hash, version, state, and authority.
3. The destination durably reserves the RootCID for that exact offer and only then signs acceptance with its Ed25519 key.
4. The source verifies the signature against the pinned public key for the destination NodeID.
5. Acceptance is included in causal evidence. When the transition is replicated, the destination requires it to match its durable reservation before persisting it.
6. Entity recovery requires proof of possession of the private key associated with the NodeID that became the current custodian. The outgoing custodian may recover in relay mode only with a `DurableReconciler` (for example, `FileOutboxReplicator`); that process remains permanently read-only and can only complete pending delivery.

La reserva es fail-closed: no caduca ni se libera automáticamente. Al persistirse el registro de handoff, el destino marca la reserva como completada; solo entonces puede aceptar una nueva oferta cuyo origen sea el último custodio y cuya versión sea posterior. Si el origen falla después de reservar pero antes de completar el handoff, el destino no activa la entidad y rechaza ofertas alternativas hasta intervención operativa. Esto prioriza exclusividad sobre disponibilidad.

Reservations are fail-closed: they do not expire or release automatically. Once the handoff record is persisted, the destination marks the reservation completed; only then may it accept a new offer from the latest custodian at a later version. If the source fails after reservation but before completing the handoff, the destination does not activate the entity and rejects competing offers until operator intervention. This prioritizes exclusivity over availability.

## Sincronización pull de historia / Pull-based history synchronization

El endpoint `GET /v1/history?root_cid=...` exporta una instantánea completa del journal, firmada con Ed25519 por el NodeID configurado en el receptor. El cliente `HTTPHistorySynchronizer` verifica la firma fijada, el RootCID, la cadena causal, la evolución de autoridad y las pruebas de custodia antes de escribir un solo registro.

The `GET /v1/history?root_cid=...` endpoint exports a complete journal snapshot signed with Ed25519 by the NodeID configured on the receiver. `HTTPHistorySynchronizer` verifies the pinned signature, RootCID, causal chain, authority evolution, and custody proofs before writing any record.

La sincronización compara el prefijo local con el remoto. Si coinciden, agrega únicamente el sufijo faltante; repetir la operación es idempotente y un fallo durante la escritura puede reanudarse. Si las historias divergen o la copia local es más larga, devuelve `ErrHistoryDivergence` y no intenta resolver conflictos automáticamente. El snapshot está limitado a 16 MiB; no hay paginación incremental todavía.

Synchronization compares the local prefix with the remote history. If they match, it appends only the missing suffix; repeating the operation is idempotent and a write failure can be resumed. If histories diverge or the local copy is longer, it returns `ErrHistoryDivergence` and does not attempt automatic conflict resolution. The snapshot is limited to 16 MiB; incremental pagination is not implemented yet.

Ejecutar `Sync` durante el arranque, antes de `RecoverEntity`. No sincronizar el journal mientras una entidad del mismo RootCID esté activa y escribiendo. Para historias con transferencias previas, el verificador de custodia debe disponer de las claves públicas fijadas de los nodos históricos.

Run `Sync` during startup, before `RecoverEntity`. Do not synchronize a journal while an Entity with the same RootCID is active and writing. For histories containing previous custody transfers, the custody verifier must have the pinned public keys for historical nodes.



## Replicación de contenido direccionado / Content-addressed block replication

El endpoint `/v1/content/{cid}?root_cid=...&entity_version=...&manifest_cid=...` recibe bloques firmados y también sirve bloques firmados para la sincronización pull. El sobre Ed25519 vincula el NodeID firmante, RootCID, versión de entidad, CID del manifiesto, CID del bloque y bytes. El CID del bloque y el CID del manifiesto son tipos distintos en la API.

El emisor envía primero el bloque del manifiesto y después cada bloque referenciado. El receptor comprueba la firma contra la clave fijada, el hash del CID, RootCID/versión del manifiesto y la pertenencia/tamaño de cada bloque de contenido. Rechaza bloques que no estén referenciados por ese manifiesto. El registro de entidad solo se persiste después de verificar que el manifiesto y todos sus bloques están disponibles en el almacén local.

`HTTPReplicatorConfig.ContentStore`, `HTTPRecordReceiverConfig.ContentStore` y `HTTPHistorySynchronizerConfig.ContentStore` deben apuntar a almacenes compatibles. Si el registro tiene un Content Manifest CID y el emisor o receptor no dispone de almacén, la replicación falla de forma cerrada. Los bloques se transfieren antes del registro; una entrega parcial puede dejar bloques inmutables todavía no referenciados, pero el reintento es idempotente. No hay garbage collection.

Durante `HTTPHistorySynchronizer.Sync`, primero se valida la historia remota y se compara el prefijo local. Solo si no existe divergencia se descargan y verifican los manifiestos/bloques faltantes; después se añade el sufijo de registros. Ejecutar esta sincronización al arrancar, antes de `RecoverEntity`, y no mientras la entidad esté activa.

The `/v1/content/{cid}?root_cid=...&entity_version=...&manifest_cid=...` endpoint accepts signed blocks and also serves signed blocks for pull synchronization. The Ed25519 envelope binds signer NodeID, RootCID, entity version, manifest CID, block CID, and bytes. Block CID and manifest CID are distinct types in the API.

The sender transmits the manifest block first, followed by each referenced block. The receiver checks the pinned signer key, CID hash, manifest RootCID/version, and membership/size of every content block. It rejects blocks not referenced by that manifest. The entity record is persisted only after the manifest and all its blocks are verified as locally available.

`HTTPReplicatorConfig.ContentStore`, `HTTPRecordReceiverConfig.ContentStore`, and `HTTPHistorySynchronizerConfig.ContentStore` must point to compatible stores. If a record has a Content Manifest CID and the sender or receiver has no store, replication fails closed. Blocks are transferred before the record; partial delivery may leave immutable but not-yet-referenced blocks, while retry is idempotent. Garbage collection is not implemented.

During `HTTPHistorySynchronizer.Sync`, remote history is validated and the local prefix is compared first. Only if there is no divergence are missing manifests/blocks downloaded and verified; the missing record suffix is appended afterward. Run this synchronization at startup, before `RecoverEntity`, and not while the entity is active.

El transporte limita cada bloque a 16 MiB. No hay fragmentación/chunking de archivos grandes, DAG IPFS, pinning ni descubrimiento de proveedores. Las pruebas nuevas cubren transferencia entre journals y almacenes independientes mediante TLS local, sincronización pull de contenido, rechazo de firmas inválidas y rechazo de bloques no referenciados. Son pruebas de integración dentro del host de CI; no prueban particiones entre hosts, provisioning/rotación de claves de producción ni IPFS distribuido.

The transport limits each block to 16 MiB. There is no chunking for large files, IPFS DAG, pinning, or provider discovery. New tests cover transfer between independent journals and stores over local TLS, pull synchronization of content, rejection of invalid signatures, and rejection of unreferenced blocks. These are integration tests within the CI host; they do not prove cross-host partition behavior, production key provisioning/rotation, or distributed IPFS.

## Configuración conceptual / Configuration outline

El receptor debe abrir un \`FileCustodyReservations\` persistente y configurar \`HTTPRecordReceiver\` con su propio \`NodeID\`, clave privada, claves públicas confiables del origen y un verificador de pruebas históricas. El servidor debe enrutar tanto \`ReplicationHTTPPath\` como \`CustodyAcceptanceHTTPPath\` al mismo receptor.

The receiver must open a persistent \`FileCustodyReservations\` registry and configure \`HTTPRecordReceiver\` with its own \`NodeID\`, private key, trusted source public keys, and a verifier for historical proofs. The server must route both \`ReplicationHTTPPath\` and \`CustodyAcceptanceHTTPPath\` to the same receiver.

El origen configura \`HTTPRemoteCustodyProtocol\` con su propio NodeID y clave privada, los endpoints de destino y las claves públicas fijadas de esos destinos. La clave pública local también debe estar fijada en el mapa para comprobar que la clave privada corresponde al NodeID local. Las claves privadas nunca deben guardarse en el repositorio.

The source configures \`HTTPRemoteCustodyProtocol\` with its own NodeID and private key, destination endpoints, and pinned destination public keys. Its own public key must also be pinned in the map so the adapter can verify that the private key belongs to the local NodeID. Private keys must never be stored in the repository.

## Pruebas y límites / Tests and limits

Las pruebas cubren firma y aceptación remotas, verificación del prefijo de historia, reserva durable, rechazo de una segunda oferta para el mismo RootCID, replicación del registro de handoff, bloqueo del proceso saliente, rechazo de suplantación del NodeID durante recuperación y continuación por el destino.

Tests cover remote signing and acceptance, history-prefix verification, durable reservation, rejection of a second offer for the same RootCID, replication of the handoff record, outgoing-process lockout, rejection of NodeID spoofing during recovery, and continuation by the destination.

La batería ampliada añade tres regresiones: reinicio del origen después de persistir localmente un handoff cuya replicación falla (recuperación solo como relay de solo lectura); reinicio del destino con una reserva todavía pendiente, que debe sobrevivir y seguir aceptando únicamente la misma oferta; y replay de una oferta histórica después de dos transferencias posteriores, que debe rechazarse sin crear una reserva activa. Estas pruebas usan journals y procesos de prueba locales; el reinicio se modela cerrando y reabriendo los adaptadores, no mediante corte físico de energía ni caída abrupta del sistema operativo.

The expanded suite adds three regressions: source restart after a handoff is locally persisted but replication fails (recovery is read-only relay only); destination restart with a still-pending reservation, which must survive and accept only the exact same offer; and replay of a historical offer after two later handoffs, which must be rejected without creating an active reservation. These tests use local journals and test processes; restart is modeled by closing and reopening adapters, not by physical power loss or abrupt operating-system termination.

**Garantía delimitada:** la reserva durable del destino, el registro de handoff y la prueba de posesión de clave evitan que el destino active una transferencia no registrada o una oferta competidora bajo las hipótesis de un único registro de reserva, almacenamiento durable íntegro y claves no comprometidas. No constituyen consenso distribuido ni garantizan exclusividad universal frente a fallos arbitrarios, rollback del almacenamiento, clonación de claves o particiones de red. Los almacenes usan bloqueos exclusivos del kernel en el host local, que se liberan al terminar el proceso; requieren semántica `flock` fiable. No hay expiración automática porque liberarla sin coordinación podría reabrir doble autoridad.

**Bounded guarantee:** the destination's durable reservation, handoff record, and key-possession proof prevent the destination from activating an unrecorded transfer or a competing offer under the assumptions of a single reservation registry, intact durable storage, and uncompromised keys. They are not distributed consensus and do not guarantee universal exclusivity under arbitrary failures, storage rollback, key cloning, or network partitions. The stores use exclusive kernel locks on the local host; the kernel releases them after process exit, and reliable `flock` semantics are required. There is no automatic expiry because releasing it without coordination could reopen double authority.

El receptor y los journals siguen siendo single-writer por RootCID; los bloqueos impiden aperturas concurrentes del mismo archivo en el mismo host. No hay quórum, elección de líder, multi-writer, HA ni recuperación ante pérdida de disco. La firma de nodo autentica el transporte, pero no sustituye las invariantes del dominio ni protege frente a un custodio comprometido.

The receiver and journals remain single-writer per RootCID; locks prevent concurrent opens of the same file on the same host. There is no quorum, leader election, multi-writer, HA, or disk-loss recovery. Node signatures authenticate transport but do not replace domain invariants or protect against a compromised custodian.
