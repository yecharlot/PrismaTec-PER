# Persistencia y recuperación / Persistence and Recovery

## Alcance de esta fase / Scope of this phase

Esta fase incorpora recuperación local, outbox durable y transporte HTTP(S) autenticado entre nodos con journals independientes. No convierte PER en un sistema de consenso distribuido ni demuestra despliegue productivo multi-sitio.

This phase adds local recovery, a durable outbox, and authenticated HTTP(S) transport between nodes with independent journals. It does not turn PER into a distributed-consensus system or demonstrate production multi-site deployment.

## Qué queda implementado / Implemented

- **Génesis durable:** `NewEntity` valida el estado inicial y registra un primer `Record` de tipo `GENESIS` antes de devolver la entidad.
- **Journal local:** `FileStore` agrega registros JSONL, usa permisos restrictivos y ejecuta `fsync` antes de confirmar una escritura.
- **Recuperación:** `RecoverEntity` reconstruye memoria, versión, evidencia e identificadores de transición desde un `RecordReader`.
- **Verificación:** se comprueban RootCID, NodeID, secuencia de versiones, hash de estado, encadenamiento causal, huella de autoridad e invariantes.
- **Protección contra replay:** un `TransitionID` solo puede utilizarse una vez; el identificador reservado `GENESIS` no puede reutilizarse.
- **Autoridad explícita:** ser Owner no concede automáticamente cualquier capacidad. Las capacidades operativas requieren concesiones explícitas.
- **Identidad de transporte y custodia:** `PeerID` puede cambiar durante recuperación; `RootCID` permanece estable. El cambio de `NodeID` requiere aceptación Ed25519 remota, reserva durable del destino y prueba de posesión de la clave local al recuperar bajo el nuevo custodio.

- **Durable genesis:** `NewEntity` validates the initial state and writes a `GENESIS` record before returning the entity.
- **Local journal:** `FileStore` appends JSONL records, uses restrictive permissions, and calls `fsync` before confirming a write.
- **Recovery:** `RecoverEntity` rebuilds memory, version, evidence, and transition identifiers from a `RecordReader`.
- **Verification:** RootCID, NodeID, version sequence, state hash, causal chain, authority fingerprint, and invariants are checked.
- **Replay protection:** a `TransitionID` can be used only once; the reserved `GENESIS` identifier cannot be reused.
- **Explicit authority:** being Owner does not automatically grant every capability. Operational capabilities require explicit grants.
- **Transport identity and custody:** `PeerID` may change during recovery; `RootCID` remains stable. Changing `NodeID` requires remote Ed25519 acceptance, a durable destination reservation, and proof of local key possession when recovering under the new custodian.

## Uso / Usage

```go
store, err := per.OpenFileStore("data/entity.jsonl")
if err != nil {
    return err
}
defer store.Close()

config := per.Config{
    Identity: per.Identity{
        RootCID: "root:inventory:sku-1",
        NodeID:  "node:warehouse-a",
        PeerID:  "peer:process-a",
    },
    Authority:     per.NewAuthority("owner", grants),
    Initial:       initialState,
    Authenticator: authenticator,
    Persister:     store,
    Replicator:    replicator,
    Invariants:    invariants,
}

entity, err := per.NewEntity(config) // writes GENESIS
if err != nil {
    return err
}

// After process replacement, open the same journal with a new PeerID.
config.Identity.PeerID = "peer:process-b"
recovered, err := per.RecoverEntity(ctx, config, store)
if err != nil {
    return err
}
_ = entity
_ = recovered
```

`FileStore` adquiere un bloqueo exclusivo del kernel sobre `path + ".lock"`. Una segunda instancia o proceso que intente abrir la misma ruta recibe `ErrStorageLocked`; el bloqueo se libera al cerrar o cuando el sistema operativo termina el proceso, incluso tras una caída abrupta. El archivo `.lock` se conserva deliberadamente para evitar carreras por reemplazo de inode. Esta coordinación solo es válida en sistemas de archivos locales con semántica `flock` fiable; no es un lock distribuido ni una garantía para NFS u otros sistemas remotos.

`FileStore` acquires an exclusive kernel lock on `path + ".lock"`. A second instance or process opening the same path receives `ErrStorageLocked`; the kernel releases the lock on close or process termination, including an abrupt crash. The `.lock` file is intentionally retained to avoid inode-replacement races. This coordination is only valid on local filesystems with reliable `flock` semantics; it is not a distributed lock and is not guaranteed for NFS or other remote filesystems.

## Límites conocidos / Known limits

1. **No es consenso distribuido.** No hay elección de líder, quórum, resolución de conflictos, replicación multiwriter ni tolerancia a particiones.
2. **Transferencia de custodia criptográfica.** El destino autentica la solicitud, verifica el prefijo completo de historia, reserva durablemente el RootCID y firma la oferta. El origen verifica la firma fijada; el receptor exige la reserva al persistir el handoff; la recuperación exige posesión de la clave del NodeID actual.
3. **La autoridad ya admite gobernanza directa.** Las concesiones y revocaciones se registran como transiciones y se reconstruyen desde el journal. La delegación, la rotación del Owner y las firmas criptográficas de decisiones siguen pendientes.
4. **No hay firma digital de evidencia.** SHA-256 permite detectar alteraciones accidentales o modificaciones que no recalculen toda la cadena; no demuestra quién firmó ni impide que un actor con capacidad de reescritura fabrique otra cadena.
5. **Outbox durable y sincronización de historia.** `FileOutboxReplicator` reconstruye y reintenta entregas pendientes con semántica at-least-once. `HTTPHistorySynchronizer` permite recuperar un sufijo faltante desde un snapshot firmado, siempre que los prefijos coincidan. No hay paginación incremental; los snapshots están limitados a 16 MiB.
6. **Bloqueo local interproceso.** Journal, outbox y registro de reservas adquieren bloqueos exclusivos del kernel. Un segundo proceso recibe `ErrStorageLocked`; los locks se liberan automáticamente al morir el proceso. Se requiere un filesystem local con semántica `flock` fiable. No protege entre hosts ni frente a rollback o corrupción del almacenamiento.
7. **Replicación, pull de historia y handoff HTTP probados localmente.** Los registros y snapshots de historia se autentican con Ed25519. La aceptación remota de custodia exige prefijo completo y reserva durable en el destino. Las pruebas usan servidores HTTP locales; no acreditan despliegue multi-sitio productivo, consenso ni tolerancia a particiones.

1. **Not distributed consensus.** There is no leader election, quorum, conflict resolution, multi-writer replication, or partition tolerance.
2. **Cryptographic custody transfer.** The destination authenticates the request, verifies the complete history prefix, durably reserves the RootCID, and signs the offer. The source verifies the pinned signature; the receiver requires the reservation when persisting the handoff; recovery requires possession of the current NodeID key.
3. **Authority now supports direct governance.** Grants and revocations are recorded as transitions and reconstructed from the journal. Delegation, Owner rotation, and cryptographic signatures for governance decisions remain future work.
4. **No digital signature on evidence.** SHA-256 detects changes that do not recompute the chain; it does not prove who signed or prevent an actor with rewrite access from fabricating a new chain.
5. **Durable outbox and history synchronization.** `FileOutboxReplicator` enqueues before delivery and acknowledges after the remote response. `RecoverEntity` rebuilds missing entries from the local journal and retries pending work through `Reconciler`. `HTTPHistorySynchronizer` restores a missing suffix from a signed snapshot when local and remote prefixes match. Delivery is at-least-once; snapshots are limited to 16 MiB and are not paginated.
6. **Local inter-process locking.** The journal, outbox, and reservation registry acquire exclusive kernel locks. A second process receives `ErrStorageLocked`; the kernel releases locks when a process exits. A local filesystem with reliable `flock` semantics is required. This does not coordinate across hosts or protect against storage rollback or corruption.
7. **Remote replication, history pull, and custody handoff tested locally.** Records and history snapshots are authenticated with Ed25519. Remote custody acceptance requires a complete history prefix and a durable destination reservation. Tests use local HTTP servers; they do not establish production multi-site deployment, consensus, or partition tolerance.

## Criterio de aceptación de esta fase / Phase acceptance criterion

Un proceso nuevo debe poder abrir el journal, verificar génesis e historia, recuperar el estado y la versión, rechazar un actor no autorizado y aceptar una transición con una concesión explícita. Las pruebas automatizadas de esta propiedad están en `runtime/durable_test.go`.

A new process must be able to open the journal, verify genesis and history, recover state and version, reject an unauthorized actor, and accept a transition with an explicit grant. Automated tests for this property are in `runtime/durable_test.go`.


## Autoridad gobernada / Governed authority

La autoridad deja de ser exclusivamente una configuración externa estática. Cada registro nuevo contiene una instantánea canónica de las concesiones vigentes y su huella se incorpora a la evidencia causal. La recuperación reconstruye la autoridad recorriendo el journal; el proceso que recupera la entidad no se convierte en propietario ni puede sustituir las concesiones.

Las operaciones `GrantCapability` y `RevokeCapability` implementan `AuthorityMutation` y solo pueden ejecutarse mediante `RequestTransition()` por el Owner autenticado, usando la capacidad reservada `authority.manage`. El Owner no recibe por ello capacidades operativas implícitas. Las concesiones/revocaciones avanzan la versión de la entidad y quedan vinculadas al RootCID, NodeID, TransitionID y hash causal.

Los journals anteriores a esta ampliación no contienen instantáneas de autoridad. Siguen siendo recuperables si se suministra la misma autoridad estática cuya huella fue sellada en génesis; esos journals antiguos no pueden contener mutaciones de autoridad. Los journals nuevos son autocontenidos respecto a la evolución de concesiones.

**Límite:** esto implementa gobernanza de concesiones directas por el Owner. No implementa delegación de autoridad, firmas criptográficas de las decisiones ni rotación del Owner.

Authority is no longer exclusively an external static configuration. Each new record contains a canonical snapshot of current grants, and its fingerprint is included in causal evidence. Recovery reconstructs authority by replaying the journal; the recovering process does not become the owner and cannot replace grants.

`GrantCapability` and `RevokeCapability` implement `AuthorityMutation` and can only run through `RequestTransition()` when proposed by the authenticated Owner with the reserved `authority.manage` capability. The Owner therefore still receives no implicit operational capabilities. Grants and revocations advance the entity version and are linked to RootCID, NodeID, TransitionID, and the causal hash.

Journals created before this extension contain no authority snapshots. They remain recoverable when the same static authority fingerprint sealed at genesis is supplied; such legacy journals cannot contain authority mutations. New journals are self-describing with respect to grant evolution.

**Limit:** this implements direct grant governance by the Owner. It does not implement authority delegation, cryptographic signatures for governance decisions, or Owner rotation.


## Transferencia criptográfica de custodia / Cryptographic custody transfer

La transferencia de custodia cambia `NodeID` mediante una transición ordinaria y conserva `RootCID`. Solo el Owner autenticado con la capacidad explícita `custody.transfer` puede proponerla.

El origen firma la solicitud con Ed25519. El destino autentica la clave del origen, valida que posee y ha verificado el prefijo completo hasta la versión, hash causal, estado y autoridad de la oferta, y crea una reserva durable por RootCID antes de firmar la aceptación. La firma cubre la oferta completa, incluido el desafío aleatorio. El origen verifica la clave pública fijada del destino. La transición replicada solo se persiste si coincide con la reserva durable del receptor.

La reserva es fail-closed y no caduca automáticamente. Cuando el destino persiste el registro de handoff, marca la reserva como completada y puede aceptar una nueva transferencia posterior desde el custodio vigente. Si el origen falla después de reservar pero antes del handoff, el destino no activa la entidad y rechaza ofertas competidoras. La recuperación activa exige posesión de la clave privada asociada al NodeID actual; cambiar solo Config.Identity.NodeID no basta. El custodio saliente puede reiniciar únicamente en modo relay si dispone de un `DurableReconciler` (por ejemplo, `FileOutboxReplicator`): reconcilia el journal y queda permanentemente de solo lectura.

The custody transfer changes `NodeID` through an ordinary transition and preserves `RootCID`. Only the authenticated Owner with the explicit `custody.transfer` capability may propose it.

The source signs the request with Ed25519. The destination authenticates the source key, verifies that it possesses and has validated the complete history prefix through the offer's version, causal hash, state, and authority, and creates a durable reservation per RootCID before signing acceptance. The signature covers the full offer, including its random challenge. The source verifies the destination's pinned public key. The replicated transition is persisted only if it matches the receiver's durable reservation.

The reservation is fail-closed and does not expire automatically. When the destination persists the handoff record, it marks the reservation completed and may accept a later transfer from the current custodian. If the source fails after reservation but before handoff, the destination does not activate the entity and rejects competing offers. Active recovery requires possession of the private key associated with the current NodeID; changing only Config.Identity.NodeID is insufficient. The outgoing custodian may restart only in relay mode with a `DurableReconciler` such as `FileOutboxReplicator`: it reconciles the journal and remains permanently read-only.

**Límites:** la reserva es un registro durable single-writer protegido por bloqueo del kernel en el host local; el kernel libera el bloqueo al morir el proceso, pero no coordina entre hosts ni en sistemas de archivos remotos sin semántica `flock` fiable. No existe liberación automática, consenso, quórum ni garantía universal ante rollback del almacenamiento, clonación de claves, compromiso de un nodo o particiones arbitrarias. Se prioriza seguridad fail-closed sobre disponibilidad.

**Limits:** the reservation is a durable single-writer registry protected by a kernel lock on the local host; the kernel releases the lock after process exit, but it does not coordinate across hosts or on remote filesystems without reliable `flock` semantics. There is no automatic release, consensus, quorum, or universal guarantee under storage rollback, key cloning, node compromise, or arbitrary partitions. Fail-closed safety is prioritized over availability.


## Outbox durable y reconciliación / Durable Outbox and Reconciliation

El outbox cierra dos ventanas de fallo: (1) el proceso cae después de persistir la transición local y antes de encolarla; (2) el destino acepta la transición y el proceso cae antes de guardar la confirmación local. En ambos casos, la recuperación toma el journal local como fuente de verdad, reconstruye las entradas faltantes y reintenta las no confirmadas.

The outbox closes two failure windows: (1) the process crashes after local transition persistence but before enqueueing; (2) the destination accepts a transition and the process crashes before storing the local acknowledgement. In both cases, recovery treats the local journal as authoritative, rebuilds missing entries, and retries unacknowledged deliveries.

`FileOutbox` persiste eventos de enqueue/ack en un journal JSONL separado, con append y fsync. `FileOutboxReplicator` compone ese almacenamiento con el replicador remoto. `RecoverEntity` llama a `Reconciler` únicamente después de validar la historia; si la reconciliación falla, no devuelve una entidad operativa.

`FileOutbox` persists enqueue/ack events in a separate JSONL journal using append and fsync. `FileOutboxReplicator` composes that storage with the downstream replicator. `RecoverEntity` calls `Reconciler` only after validating history; if reconciliation fails, it does not return an operational entity.

**Semántica:** entrega at-least-once. El receptor debe deduplicar por RootCID + TransitionID y comprobar Evidence.Hash. No se afirma exactly-once ni consenso. Journal y outbox son archivos distintos; la reconciliación repara la brecha entre ambos, pero no los convierte en una transacción atómica.

**Semantics:** at-least-once delivery. The receiver must deduplicate by RootCID + TransitionID and verify Evidence.Hash. Exactly-once and consensus are not claimed. The journal and outbox are separate files; reconciliation repairs the gap between them but does not make them an atomic transaction.


## Contenido versionado y recuperación / Versioned content and recovery

Cuando una entidad se crea con ContentBlockStore, el runtime persiste un manifiesto vacío de versión 0 antes del registro GENESIS. Cada transición confirmada produce un Content Manifest CID asociado a RootCID + Entity Version; los bloques de recursos conservan sus propios ContentCID. Ambos tipos de identificador son distintos.

Durante la recuperación, un journal que contenga referencias a manifiestos exige un ContentBlockStore y verifica el manifiesto canónico, su RootCID/versión y cada bloque referenciado. La recuperación falla de forma segura si falta un bloque o su hash/tamaño no coincide. Los journals históricos sin el campo content_manifest_cid siguen siendo compatibles y no reciben una referencia inventada.

La replicación HTTP transfiere el manifiesto y sus bloques firmados antes de persistir el registro; la sincronización pull descarga y verifica el contenido faltante antes de anexar el sufijo del historial. FileContentStore es local; el transporte de bloques usa HTTP(S) con firmas Ed25519 y limita cada bloque a 16 MiB. No equivale a una red IPFS ni ofrece DAG/chunking, pinning o descubrimiento de proveedores.

When an entity is created with ContentBlockStore, the runtime persists an empty version-0 manifest before the GENESIS record. Each committed transition produces a Content Manifest CID associated with RootCID + Entity Version; resource blocks keep their own ContentCID. These identifier types are distinct.

During recovery, a journal containing manifest references requires a ContentBlockStore and verifies the canonical manifest, its RootCID/version, and every referenced block. Recovery fails closed if a block is missing or its hash/size does not match. Historical journals without the content_manifest_cid field remain compatible and do not receive an invented reference.

HTTP replication transfers the manifest and its signed blocks before persisting the record; pull synchronization downloads and verifies missing content before appending the history suffix. FileContentStore is local; block transport uses HTTP(S) with Ed25519 signatures and limits each block to 16 MiB. This is not an IPFS network and does not provide DAG/chunking, pinning, or provider discovery.
