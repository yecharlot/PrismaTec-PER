# Outbox y reconciliación de replicación / Replication Outbox and Reconciliation

## Problema que resuelve / Problem addressed

Una transición puede quedar durable en el journal local y el proceso caer antes de invocar el replicador. También puede caer después de que el destino acepte el registro, pero antes de guardar localmente la confirmación. Un estado pendiente solo en memoria no sobrevive a ninguno de esos reinicios.

A transition may be durable in the local journal while the process crashes before calling the replicator. It may also crash after the destination accepts the record but before the local acknowledgement is stored. An in-memory pending flag survives neither restart.

## Implementación / Implementation

- `FileOutbox` mantiene un journal JSONL independiente, append-only, con permisos restrictivos y `fsync` para cada alta y confirmación.
- `FileOutboxReplicator` registra el trabajo en el outbox antes de entregarlo al adaptador remoto.
- Una entrega solo se elimina de pendientes después de que el adaptador remoto retorne éxito y la confirmación local quede durable.
- `RecoverEntity` invoca el contrato opcional `Reconciler` después de validar la historia. El journal local es la fuente de verdad: cada registro se vuelve a encolar de forma idempotente y se reintentan los pendientes.
- El outbox identifica trabajo mediante RootCID + TransitionID y verifica Evidence.Hash para rechazar colisiones o reutilizaciones incompatibles.

- `FileOutbox` maintains a separate append-only JSONL journal with restrictive permissions and `fsync` for every enqueue and acknowledgement.
- `FileOutboxReplicator` records work in the outbox before delivering it to the remote adapter.
- A delivery leaves the pending set only after the remote adapter returns success and the local acknowledgement is durable.
- After validating history, `RecoverEntity` invokes the optional `Reconciler` contract. The local journal is authoritative: every record is idempotently enqueued and pending work is retried.
- The outbox identifies work by RootCID + TransitionID and checks Evidence.Hash to reject conflicting reuse.

## Integración / Integration

El adaptador se compone en el borde de infraestructura:

```go
outbox, err := per.OpenFileOutbox("data/replication.outbox")
if err != nil {
    return err
}
defer outbox.Close()

replicator, err := per.NewFileOutboxReplicator(outbox, remoteReplicator)
if err != nil {
    return err
}

config.Persister = journal
config.Replicator = replicator
```

El mismo `FileOutbox` debe abrirse junto al journal durante la recuperación. El adaptador remoto debe ser idempotente por RootCID + TransitionID + Evidence.Hash: si la red pierde la respuesta después de aceptar un registro, PER lo volverá a entregar.

The same `FileOutbox` must be opened alongside the journal during recovery. The remote adapter must be idempotent by RootCID + TransitionID + Evidence.Hash: if the network loses the response after accepting a record, PER will deliver it again.

## Límites / Limits

1. Outbox y journal local son dos archivos: la reconciliación desde la historia repara la interrupción entre persistir el registro y encolarlo. No existe una transacción atómica entre ambos archivos.
2. La entrega es **at-least-once**, no exactly-once. El receptor debe deduplicar idempotentemente; no se puede prometer exactly-once sobre una red arbitraria.
3. `FileOutbox` es single-process/single-writer. No incluye bloqueo interproceso, replicación del propio outbox ni tolerancia a pérdida del disco local.
4. El éxito del adaptador remoto es el límite de confirmación. No prueba quórum, consenso, durabilidad física remota ni consistencia entre múltiples réplicas.
5. Si la reconciliación falla, `RecoverEntity` devuelve error y no expone una entidad recuperada como operativa. El operador debe corregir conectividad/adaptador y repetir recuperación.

1. The local journal and outbox are two files: reconciliation from history repairs a crash between persisting a record and enqueueing it. There is no atomic transaction across both files.
2. Delivery is **at-least-once**, not exactly-once. The receiver must deduplicate idempotently; exactly-once cannot be promised over an arbitrary network.
3. `FileOutbox` is single-process/single-writer. It has no inter-process lock, replication of the outbox itself, or tolerance for loss of the local disk.
4. Downstream adapter success is the acknowledgement boundary. It does not prove quorum, consensus, remote physical durability, or consistency among multiple replicas.
5. If reconciliation fails, `RecoverEntity` returns an error and does not expose a recovered entity as operational. The operator must repair connectivity/adapter state and retry recovery.

## Criterio de aceptación / Acceptance criterion

Después de reiniciar con un journal válido y un outbox incompleto o vacío, la recuperación debe reconstruir las entradas faltantes, entregar cada transición no confirmada, persistir confirmaciones y no volver a entregar registros ya confirmados. Las pruebas usan un adaptador remoto determinista; no demuestran interoperabilidad de red.

After restart with a valid journal and an incomplete or empty outbox, recovery must reconstruct missing entries, deliver every unacknowledged transition, persist acknowledgements, and avoid redelivering acknowledged records. Tests use a deterministic downstream adapter; they do not demonstrate network interoperability.


## Outbox durable y reconciliación / Durable Outbox and Reconciliation

El outbox cierra dos ventanas de fallo: (1) el proceso cae después de persistir la transición local y antes de encolarla; (2) el destino acepta la transición y el proceso cae antes de guardar la confirmación local. En ambos casos, la recuperación toma el journal local como fuente de verdad, reconstruye las entradas faltantes y reintenta las no confirmadas.

The outbox closes two failure windows: (1) the process crashes after local transition persistence but before enqueueing; (2) the destination accepts a transition and the process crashes before storing the local acknowledgement. In both cases, recovery treats the local journal as authoritative, rebuilds missing entries, and retries unacknowledged deliveries.

`FileOutbox` persiste eventos de enqueue/ack en un journal JSONL separado, con append y fsync. `FileOutboxReplicator` compone ese almacenamiento con el replicador remoto. `RecoverEntity` llama a `Reconciler` únicamente después de validar la historia; si la reconciliación falla, no devuelve una entidad operativa.

`FileOutbox` persists enqueue/ack events in a separate JSONL journal using append and fsync. `FileOutboxReplicator` composes that storage with the downstream replicator. `RecoverEntity` calls `Reconciler` only after validating history; if reconciliation fails, it does not return an operational entity.

**Semántica:** entrega at-least-once. El receptor debe deduplicar por RootCID + TransitionID y comprobar Evidence.Hash. No se afirma exactly-once ni consenso. Journal y outbox son archivos distintos; la reconciliación repara la brecha entre ambos, pero no los convierte en una transacción atómica.

**Semantics:** at-least-once delivery. The receiver must deduplicate by RootCID + TransitionID and verify Evidence.Hash. Exactly-once and consensus are not claimed. The journal and outbox are separate files; reconciliation repairs the gap between them but does not make them an atomic transaction.
