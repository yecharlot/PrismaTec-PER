# Replicación HTTP autenticada / Authenticated HTTP Replication

## Propósito / Purpose

Esta implementación conecta dos nodos PER mediante HTTP(S), sin compartir journal ni sistema de archivos. El nodo emisor firma cada registro con Ed25519. El receptor valida la clave fijada para el NodeID, comprueba la secuencia causal y persiste el registro en su propio journal antes de responder.

This implementation connects two PER nodes over HTTP(S), without sharing a journal or filesystem. The sender signs each record with Ed25519. The receiver validates the pinned key for the NodeID, checks causal sequence, and persists the record to its own journal before responding.

## Contrato de confianza / Trust contract

- Cada NodeID debe tener una clave pública Ed25519 registrada explícitamente en el receptor.
- No existe trust-on-first-use, descubrimiento automático ni autoridad certificadora implícita.
- La clave privada pertenece al custodio emisor y debe almacenarse fuera del repositorio, con permisos y respaldo adecuados.
- HTTPS es obligatorio por defecto. HTTP plano solo se permite activando explícitamente AllowInsecureHTTP, reservado para pruebas locales.
- Las redirecciones HTTP se rechazan para evitar reenviar solicitudes firmadas a otro destino.
- La transición de custodia se firma con la clave del custodio saliente. Los registros posteriores deben firmarse con la clave del nuevo NodeID.
- Si la historia contiene transferencias de custodia, el receptor debe configurar un CustodyProtocol capaz de verificar las pruebas históricas; no debe aceptar bytes de prueba sin verificación.

Each NodeID must have an explicitly pinned Ed25519 public key at the receiver. There is no trust-on-first-use, automatic discovery, or implicit certificate authority. The sender's private key must be stored outside the repository. HTTPS is mandatory by default; plaintext HTTP is an explicit local-test option. Redirects are rejected. A custody-transfer record is signed by the outgoing custodian; later records must be signed by the new NodeID. Receivers handling custody history must configure a verifier for those historical proofs.

## Emisor / Sender

```go
publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
if err != nil {
    return err
}
// Register publicKey out-of-band with the destination under node:warehouse-a.
// Store privateKey securely; never commit it.
replicator, err := per.NewHTTPReplicator(per.HTTPReplicatorConfig{
    Endpoint:   "https://replica.example/v1/records",
    SignerNodeID: "node:warehouse-a",
    PrivateKey: privateKey,
})
if err != nil {
    return err
}
config.Replicator = replicator
```

## Receptor / Receiver

```go
store, err := per.OpenFileStore("data/replica.journal")
if err != nil {
    return err
}
defer store.Close()

receiver, err := per.NewHTTPRecordReceiver(per.HTTPRecordReceiverConfig{
    Store: store,
    TrustedNodeKeys: map[per.NodeID]ed25519.PublicKey{
        "node:warehouse-a": publicKey,
    },
})
if err != nil {
    return err
}

mux := http.NewServeMux()
mux.Handle(per.ReplicationHTTPPath, receiver)
server := &http.Server{Addr: ":8443", Handler: mux}
return server.ListenAndServeTLS("server.crt", "server.key")
```

El receptor utiliza su propio FileStore. La clave pública debe entregarse por un canal de confianza independiente del transporte que se está habilitando.

The receiver uses its own FileStore. The public key must be provisioned through a trust channel independent of the transport being established.

## Validaciones / Validation

El receptor valida firma del nodo, identidad RootCID, génesis, versión esperada, hash de estado, hash causal, encadenamiento, continuidad de NodeID, evolución de autoridad y prueba de custodia cuando corresponda. Una repetición exacta de RootCID + TransitionID se confirma sin volver a escribir; la reutilización conflictiva se rechaza.

The receiver validates node signature, RootCID, genesis, expected version, state hash, causal hash, chain linkage, NodeID continuity, authority evolution, and custody proof when applicable. An exact replay of RootCID + TransitionID is acknowledged without another append; conflicting reuse is rejected.

El endpoint acepta POST en `/v1/records`. Responde 201 al persistir un registro nuevo, 200 al reconocer un duplicado idéntico, 401 ante un firmante no confiable o firma inválida, 409 ante conflictos o secuencias fuera de orden, 422 ante registros estructuralmente inválidos y 500 ante fallos del journal.

The endpoint accepts POST at `/v1/records`. It returns 201 for a newly persisted record, 200 for an identical duplicate, 401 for an untrusted signer or invalid signature, 409 for conflicts or out-of-order records, 422 for structurally invalid records, and 500 for journal failures.

## Pruebas y límites / Tests and Limits

Las pruebas usan dos FileStore independientes y un servidor HTTP local de prueba. Cubren transferencia de registros, deduplicación, respuesta perdida después de persistencia, reintento, firma inválida y entrega fuera de orden.

Tests use two independent FileStore instances and a local HTTP test server. They cover record transfer, deduplication, a lost response after durable acceptance, retry, invalid signatures, and out-of-order delivery.

Esto demuestra interoperabilidad HTTP en pruebas locales, no despliegue productivo multi-sitio. El receptor es single-process/single-writer; no hay consenso, quórum, multi-writer, elección de líder, bloqueo interproceso, sincronización de historia por pull ni tolerancia a pérdida del disco. La firma acredita que el registro fue emitido por la clave del NodeID; no convierte un nodo comprometido en confiable ni reemplaza las reglas de autoridad del dominio. Las invariantes específicas del dominio deben estar verificadas por el custodio antes de generar la evidencia.

This demonstrates HTTP interoperability in local tests, not production multi-site deployment. The receiver remains single-process/single-writer; there is no consensus, quorum, multi-writer, leader election, inter-process lock, pull-based history synchronization, or disk-loss tolerance. A signature proves issuance by the NodeID key; it does not make a compromised node trustworthy or replace domain authority rules. Domain-specific invariants must be enforced by the custodian before evidence is produced.
