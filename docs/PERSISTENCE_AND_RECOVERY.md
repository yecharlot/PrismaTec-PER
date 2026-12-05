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
- **Identidad de transporte:** al recuperar la entidad puede cambiar `PeerID`, pero RootCID y NodeID deben coincidir. El cambio de NodeID se registra mediante una transición con aceptación verificable del destino; el protocolo concreto de red y claves es un adaptador externo.

- **Durable genesis:** `NewEntity` validates the initial state and writes a `GENESIS` record before returning the entity.
- **Local journal:** `FileStore` appends JSONL records, uses restrictive permissions, and calls `fsync` before confirming a write.
- **Recovery:** `RecoverEntity` rebuilds memory, version, evidence, and transition identifiers from a `RecordReader`.
- **Verification:** RootCID, NodeID, version sequence, state hash, causal chain, authority fingerprint, and invariants are checked.
- **Replay protection:** a `TransitionID` can be used only once; the reserved `GENESIS` identifier cannot be reused.
- **Explicit authority:** being Owner does not automatically grant every capability. Operational capabilities require explicit grants.
- **Transport identity:** recovery may use a new `PeerID`, but RootCID and NodeID must match. Changing NodeID is recorded through a transition with verifiable destination acceptance; the concrete network and key protocol is an external adapter.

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

En una sustitución real del proceso, el proceso anterior debe cerrar su journal antes de que el nuevo lo abra. `FileStore` está diseñado para un único escritor y una instancia por ruta dentro de un proceso.

For an actual process replacement, the old process must close its journal before the new process opens it. `FileStore` is designed for one writer and one instance per path within a process.

## Límites conocidos / Known limits

1. **No es consenso distribuido.** No hay elección de líder, quórum, resolución de conflictos, replicación multiwriter ni tolerancia a particiones.
2. **Transferencia de custodia limitada.** El journal puede registrar un cambio de NodeID con aceptación verificable y la recuperación puede continuar bajo el nuevo custodio. No hay consenso distribuido ni interoperabilidad de red incorporada.
3. **La autoridad ya admite gobernanza directa.** Las concesiones y revocaciones se registran como transiciones y se reconstruyen desde el journal. La delegación, la rotación del Owner y las firmas criptográficas de decisiones siguen pendientes.
4. **No hay firma digital de evidencia.** SHA-256 permite detectar alteraciones accidentales o modificaciones que no recalculen toda la cadena; no demuestra quién firmó ni impide que un actor con capacidad de reescritura fabrique otra cadena.
5. **No hay outbox de replicación.** Si persistencia local tiene éxito y replicación falla, puede existir un registro durable aún no confirmado por el adaptador remoto. El journal local es recuperable, pero la reconciliación de réplicas requiere una fase posterior.
6. **Single writer.** No abrir el mismo archivo desde varios procesos o instancias concurrentes. No se implementa bloqueo interproceso.
7. **Replicación HTTP demostrada en pruebas locales.** El adaptador HTTP(S) firma registros con Ed25519 y el receptor valida la secuencia antes de persistir en un FileStore independiente. Las pruebas usan servidores HTTP locales; no acreditan despliegue productivo multi-sitio, consenso, bloqueo interproceso ni operación bajo particiones. La aceptación de custodia entre nodos sigue dependiendo de un CustodyProtocol criptográfico separado.

1. **Not distributed consensus.** There is no leader election, quorum, conflict resolution, multi-writer replication, or partition tolerance.
2. **Limited custody transfer.** The journal can record a NodeID change with verifiable acceptance and recovery can continue under the new custodian. Distributed consensus and built-in network interoperability are not provided.
3. **Authority now supports direct governance.** Grants and revocations are recorded as transitions and reconstructed from the journal. Delegation, Owner rotation, and cryptographic signatures for governance decisions remain future work.
4. **No digital signature on evidence.** SHA-256 detects changes that do not recompute the chain; it does not prove who signed or prevent an actor with rewrite access from fabricating a new chain.
5. **Durable outbox and reconciliation.** `FileOutboxReplicator` enqueues before delivery and acknowledges after the remote response. `RecoverEntity` rebuilds missing entries from the local journal and retries pending work through `Reconciler`. Delivery is at-least-once and requires idempotent receiver deduplication.
6. **Single writer.** Do not open the same file from multiple processes or concurrent instances. Inter-process locking is not implemented.
7. **No interoperability between independent nodes demonstrated.** Tests use a shared journal and deterministic acceptance protocol; they do not establish remote deployment, consensus, locking across independent journals, or operation through partitions.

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


## Transferencia de custodia / Custody transfer

La transferencia de custodia cambia el `NodeID` mediante una transición ordinaria de la entidad. No modifica el `RootCID`. Solo el Owner autenticado, con la concesión explícita `custody.transfer`, puede proponerla.

El runtime genera un desafío aleatorio y entrega al protocolo una oferta que queda vinculada a RootCID, custodio saliente, custodio entrante, TransitionID, versión esperada, hash de la evidencia anterior, hash del estado y huella de autoridad. El protocolo debe obtener una aceptación del destino y verificar una prueba criptográfica asociada a todos esos campos. El destino solo debe aceptar después de poseer y verificar el prefijo completo de historia hasta el hash anterior indicado en la oferta.

La aceptación se incluye en la evidencia causal y, por tanto, queda cubierta por su hash. La recuperación vuelve a verificar la prueba mediante el mismo contrato `CustodyProtocol`; no basta con que el journal contenga bytes no vacíos. Tras confirmar la transición, el proceso saliente queda en estado relinquished y no puede volver a mutar la entidad. El nuevo custodio debe recuperar la historia con su NodeID y PeerID propios para continuar.

El contrato del protocolo es deliberadamente un adaptador: PER define los datos que deben quedar vinculados y el punto de verificación, pero la autenticación criptográfica concreta, el intercambio de red y la custodia de claves dependen de la implementación del adaptador.

**Límites:** esta fase no implementa consenso distribuido, bloqueo de dos journals independientes, descubrimiento de nodos, rotación del Owner ni una autoridad certificadora común. El adaptador de destino debe garantizar que la aceptación procede de una clave/controlador confiable del NodeID entrante y que el destino ya tiene la historia anterior. La prueba automatizada usa un protocolo determinista de test; no constituye una prueba de interoperabilidad de red.

Custody transfer changes `NodeID` through an ordinary entity transition without changing `RootCID`. Only the authenticated Owner with an explicit `custody.transfer` grant may propose it.

The runtime generates a random challenge and gives the protocol an offer bound to RootCID, outgoing custodian, incoming custodian, TransitionID, expected version, previous evidence hash, state hash, and authority fingerprint. The protocol must obtain destination acceptance and verify a cryptographic proof bound to every field. The destination should accept only after possessing and verifying the complete history prefix through the previous hash in the offer.

Acceptance is included in causal evidence and therefore covered by its hash. Recovery verifies the proof again through the same `CustodyProtocol` contract; non-empty bytes in the journal are not sufficient. Once the transition is committed, the outgoing process becomes relinquished and can no longer mutate the entity. The new custodian must recover history using its own NodeID and PeerID before continuing.

The protocol is intentionally an adapter: PER defines the fields that must be bound and the verification boundary, while concrete cryptographic authentication, network exchange, and key custody depend on the adapter implementation.

**Limits:** this phase does not implement distributed consensus, locking across independent journals, node discovery, Owner rotation, or a common certificate authority. The destination adapter must ensure acceptance comes from a trusted key/controller for the incoming NodeID and that the destination already possesses the prior history. The automated test uses a deterministic test protocol; it is not proof of network interoperability.


## Outbox durable y reconciliación / Durable Outbox and Reconciliation

El outbox cierra dos ventanas de fallo: (1) el proceso cae después de persistir la transición local y antes de encolarla; (2) el destino acepta la transición y el proceso cae antes de guardar la confirmación local. En ambos casos, la recuperación toma el journal local como fuente de verdad, reconstruye las entradas faltantes y reintenta las no confirmadas.

The outbox closes two failure windows: (1) the process crashes after local transition persistence but before enqueueing; (2) the destination accepts a transition and the process crashes before storing the local acknowledgement. In both cases, recovery treats the local journal as authoritative, rebuilds missing entries, and retries unacknowledged deliveries.

`FileOutbox` persiste eventos de enqueue/ack en un journal JSONL separado, con append y fsync. `FileOutboxReplicator` compone ese almacenamiento con el replicador remoto. `RecoverEntity` llama a `Reconciler` únicamente después de validar la historia; si la reconciliación falla, no devuelve una entidad operativa.

`FileOutbox` persists enqueue/ack events in a separate JSONL journal using append and fsync. `FileOutboxReplicator` composes that storage with the downstream replicator. `RecoverEntity` calls `Reconciler` only after validating history; if reconciliation fails, it does not return an operational entity.

**Semántica:** entrega at-least-once. El receptor debe deduplicar por RootCID + TransitionID y comprobar Evidence.Hash. No se afirma exactly-once ni consenso. Journal y outbox son archivos distintos; la reconciliación repara la brecha entre ambos, pero no los convierte en una transacción atómica.

**Semantics:** at-least-once delivery. The receiver must deduplicate by RootCID + TransitionID and verify Evidence.Hash. Exactly-once and consensus are not claimed. The journal and outbox are separate files; reconciliation repairs the gap between them but does not make them an atomic transaction.
