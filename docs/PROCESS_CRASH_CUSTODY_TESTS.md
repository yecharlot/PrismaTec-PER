# Abrupt process-death custody test / Prueba de custodia ante muerte abrupta del proceso

## ES — Escenario y garantías observadas

La prueba automatizada `TestTwoProcessCustodyHandoffSurvivesAbruptSourceDeath` modela dos procesos Go independientes, cada uno con su propio journal durable. El destino ejecuta un servidor HTTP de prueba; el origen se inicia como un segundo proceso del mismo binario de test.

Secuencia:

1. El proceso de preparación crea la entidad y persiste el registro GENESIS en el journal del origen.
2. El journal de génesis se copia al journal independiente del destino. El destino configura claves Ed25519 fijadas para ambos NodeID y abre un registro durable de reservas de custodia.
3. El proceso hijo recupera la entidad como custodio de origen, usando su clave privada Ed25519 y el endpoint HTTP del destino.
4. El origen solicita la aceptación remota. El destino valida la firma del origen, verifica el prefijo de historia, reserva durablemente la oferta y devuelve una prueba Ed25519 ligada a la oferta.
5. El origen valida la prueba y persiste localmente la transición de custodia, con el NodeID destino.
6. El replicador añade el registro al FileOutbox, sincroniza el evento durable y trata de entregarlo a un endpoint de replicación deliberadamente inaccesible.
7. El proceso hijo termina mediante `os.Exit(86)` dentro del replicador. No ejecuta `defer`, no cierra ordenadamente el journal ni el outbox y deja el registro de transferencia sin confirmar en la cola.
8. El proceso padre verifica que el sistema operativo liberó los locks, reabre el journal y el outbox, comprueba la historia completa y la reserva pendiente.
9. El proceso de recuperación reconstruye el trabajo pendiente desde el journal, reintenta la entrega HTTP firmada y el destino valida firma, secuencia causal, aceptación y reserva antes de persistir el handoff y completar la reserva.
10. El destino recupera la entidad con su propia clave privada y realiza una transición posterior. La clave antigua no puede recuperar la entidad con el NodeID de origen.

La prueba falla si el registro durable se pierde, si el outbox no conserva el trabajo, si el destino no conserva la reserva, si la firma o la historia no validan, si el destino no puede recuperar la entidad o si el origen antiguo vuelve a activarse como custodio.

## EN — Scenario and observed guarantees

The automated test `TestTwoProcessCustodyHandoffSurvivesAbruptSourceDeath` models two independent Go processes, each with its own durable journal. The destination runs a TLS test server with its test certificate explicitly pinned by the source; the source is launched as a separate process of the same test binary.

Sequence:

1. The setup process creates the entity and persists GENESIS to the source journal.
2. The genesis record is copied into the destination's independent journal. The destination pins Ed25519 keys for both NodeIDs and opens a durable custody-reservation store.
3. The child process recovers the entity as source custodian, using its Ed25519 private key and the destination HTTP endpoint.
4. The source requests remote acceptance. The destination verifies the source signature and history prefix, durably reserves the offer, and returns an Ed25519 proof bound to that offer.
5. The source verifies the proof and persists the custody transition locally with the destination NodeID.
6. The replicator enqueues the record in FileOutbox, durably syncs the event, and attempts delivery to a deliberately unreachable replication endpoint.
7. The child process terminates with `os.Exit(86)` inside the replicator. It does not execute `defer`, cleanly close the journal or outbox, or acknowledge the queued handoff.
8. The parent verifies that the OS released the locks, reopens the journal and outbox, and checks the complete history and pending destination reservation.
9. The recovery process reconstructs pending work from the journal, retries signed HTTP delivery, and the destination validates the signature, causal sequence, acceptance proof, and reservation before persisting the handoff and completing the reservation.
10. The destination recovers the entity with its own private key and performs a subsequent transition. The old key cannot recover the entity under the source NodeID.

The test fails if the durable record is lost, the outbox does not retain work, the destination loses its reservation, signature or history validation fails, the destination cannot recover the entity, or the former source can reactivate as custodian.

## Alcance y límites / Scope and limits

- This is an OS-process crash test, not a physical power-loss test. It uses `os.Exit`, which bypasses Go cleanup, but does not simulate kernel panic, VM reset, disk-controller cache loss, filesystem corruption, or hardware failure.
- The destination HTTP server remains running while the source process dies. Destination-process death is covered separately by reservation restart tests, not simultaneously in this scenario.
- The custody request and replication recovery use loopback HTTPS with an ephemeral test certificate explicitly trusted by the source client. Ed25519 signatures and pinned NodeID keys are real. The deliberately unavailable endpoint is used only to force the outbox failure window. Production deployment must securely provision, protect, rotate, and revoke keys and use certificates anchored in the deployment's trust policy.
- The test validates one handoff and recovery path. It does not prove consensus, quorum, universal split-brain prevention, leader election, multi-writer safety, HA, or correctness under arbitrary network partitions.
- The test's process boundaries and local filesystem are real, but both processes run on the same CI host and filesystem. It does not establish cross-host filesystem semantics or network behavior across physical machines.
- Existing outbox and crash-stress tests remain complementary; passing this test does not replace them.
