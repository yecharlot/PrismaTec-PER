# Destination crash and custody contention tests / Pruebas de caída del destino y contención de custodia

## ES — Caída real del proceso destino después de persistir el handoff

La prueba `TestDestinationCrashAfterHandoffPersistRecoversIdempotently` ejecuta el servidor de custodia en un proceso Go hijo separado. Origen y destino usan journals y registros de reservas distintos. El tráfico entre procesos usa TLS con certificado de laboratorio explícitamente confiado y firmas Ed25519 con claves NodeID fijadas.

Secuencia observada:

1. El origen crea GENESIS y el destino recibe una copia independiente del prefijo.
2. El proceso destino abre su journal y su registro durable de reservas, y publica los endpoints de aceptación y replicación.
3. El origen solicita aceptación remota. El destino autentica la solicitud, verifica el estado/historia y persiste la reserva.
4. El origen persiste localmente la transición de custodia y envía el registro firmado al destino.
5. El destino persiste y sincroniza el registro de transferencia en su journal.
6. Antes de que pueda persistir el evento `complete` de la reserva o devolver HTTP, el proceso destino termina deliberadamente con `os.Exit(87)`. No ejecuta `defer` ni cierre ordenado.
7. El origen recibe un error y conserva la transición pendiente; no cambia su identidad ni versión y bloquea mutaciones alternativas.
8. Se reabren los archivos del destino en un proceso distinto. Se comprueba que el registro de transferencia ya está durable y que la reserva permanece pendiente.
9. El proceso destino se inicia de nuevo. El origen reintenta exactamente el mismo TransitionID y registro causal.
10. El receptor reconoce el registro duplicado exacto, completa idempotentemente la reserva pendiente y devuelve éxito sin anexar una segunda copia.
11. El origen confirma la transferencia y se bloquea como custodio saliente. Tras terminar el segundo proceso destino, se vuelven a abrir journal y reservas para comprobar que la historia contiene una sola transferencia y que la reserva completada persiste.

Este caso cubre la ventana posterior al append durable en destino y anterior a la confirmación durable de la reserva. No es una simulación de cierre normal: el proceso servidor termina sin ejecutar sus deferencias.

## EN — Destination process death after durable handoff append

The `TestDestinationCrashAfterHandoffPersistRecoversIdempotently` test runs the custody receiver in a separate Go child process. Source and destination use independent journals and reservation stores. Inter-process traffic uses TLS with an explicitly trusted lab certificate and Ed25519 signatures with pinned NodeID keys.

Observed sequence:

1. The source creates GENESIS and the destination receives an independent copy of the history prefix.
2. The destination process opens its journal and durable reservation registry and serves custody-acceptance and replication endpoints.
3. The source requests remote acceptance. The destination authenticates the request, verifies state/history, and durably reserves the offer.
4. The source persists its custody transition locally and sends the signed record to the destination.
5. The destination persists and syncs the handoff record to its journal.
6. Before the reservation `complete` event can be persisted or an HTTP response returned, the destination process deliberately terminates with `os.Exit(87)`. No deferred cleanup or graceful close runs.
7. The source receives an error and retains its pending transition; its identity and version do not advance, and alternative mutations remain blocked.
8. The destination files are reopened in a separate process context. The handoff record is present and durable, while the reservation remains pending.
9. The destination process starts again. The source retries the exact same TransitionID and causal record.
10. The receiver recognizes the exact duplicate record, idempotently completes the pending reservation, and returns success without appending a second copy.
11. The source commits the transfer and becomes read-only as the former custodian. After the second destination process is terminated, the journal and reservation registry are reopened to verify one handoff record and a durable completed reservation.

This covers the failure window after the destination's durable append but before durable reservation completion. The server process terminates without running deferred cleanup.

## ES — Ofertas competidoras simultáneas

`TestConcurrentCompetingCustodyOffersOnlyOneReservationWins` lanza 24 solicitudes firmadas, con TransitionID y desafío diferentes, todas vinculadas al mismo RootCID y al mismo prefijo de historia. Las solicitudes comienzan concurrentemente contra el endpoint TLS de aceptación.

El resultado exigido es exactamente una respuesta HTTP 200 y 23 respuestas HTTP 409. La prueba verifica además que solo la oferta ganadora puede verificarse en el registro durable; las otras 23 no pueden consumir ni sustituir la reserva.

## EN — Concurrent competing offers

`TestConcurrentCompetingCustodyOffersOnlyOneReservationWins` launches 24 signed requests with distinct TransitionIDs and challenges, all bound to the same RootCID and history prefix. Requests begin concurrently against the TLS custody-acceptance endpoint.

The required result is exactly one HTTP 200 and 23 HTTP 409 responses. The test also verifies that only the winning offer can be verified in the durable registry; the other 23 cannot consume or replace the reservation.

## Alcance y límites / Scope and limits

- These tests use separate OS processes for the destination crash scenario, but both processes run on the same CI host and local filesystem. They do not prove cross-host storage or network behavior.
- The process crash is an intentional `os.Exit` at a precise application boundary. It is not physical power loss, kernel panic, VM reset, disk-cache loss, or filesystem corruption.
- The TLS certificate and Ed25519 keys are generated for the test. Production requires secure key provisioning, storage, rotation, revocation, and a deployment-managed certificate trust policy.
- The 24-way contention test verifies serialized reservation behavior at one destination process. It is not a distributed consensus or quorum test.
- Passing these tests does not establish universal split-brain prevention under arbitrary partitions, HA, leader election, multi-writer operation, or consensus.
