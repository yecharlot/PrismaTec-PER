# Pruebas de límites de append y caída durante escritura / Append-boundary and write-crash tests

## Alcance

Esta campaña prueba las ventanas internas de escritura de los journals de `FileStore` y `FileCustodyReservations`. Se añadió una interfaz interna mínima de archivo (`durableFile`) que `os.File` satisface sin alterar el comportamiento de producción. Los tests sustituyen esa interfaz por wrappers deterministas para provocar escrituras cortas, errores de `Sync()` y terminación abrupta del proceso.

This campaign tests internal write windows in the `FileStore` and `FileCustodyReservations` journals. A minimal internal file interface (`durableFile`) is satisfied by `os.File` and does not change production behavior. Tests replace that interface with deterministic wrappers to inject short writes, `Sync()` failures, and abrupt process termination.

## Casos ejecutados por la suite / Test cases

- `TestJournalCrashDuringPartialAppendFailsClosedAndPreservesPrefix`: el proceso hijo escribe solo parte de una línea JSON y termina con `os.Exit(91)`. El prefijo previamente durable permanece byte por byte; el journal queda con cola incompleta y `OpenFileStore` la rechaza.
- `TestJournalCrashAfterCompleteWriteBeforeSyncReopensExactlyOnce`: el proceso hijo completa `Write()` y termina antes de invocar `Sync()`. En el mismo host/OS, la línea completa queda visible al reabrir; el retry exacto no duplica el registro.
- `TestJournalAppendRollsBackShortWriteAndSyncFailure`: se inyectan una escritura corta y un error de `Sync()`. Se verifica rollback, ausencia de mutación lógica y retry correcto.
- `TestReservationCrashDuringPartialAppendFailsClosed`: muerte del proceso en medio del evento de reserva; la cola truncada es rechazada al reabrir.
- `TestReservationCrashAfterCompleteWriteBeforeSyncRecoversExactOffer`: muerte después de completar la línea y antes de `Sync()`; se verifica recuperación de la oferta visible.
- `TestReservationAppendRollsBackShortWriteAndSyncFailure`: rollback de escritura corta/error de sincronización y retry de la misma oferta.
- `TestFileStoreKernelLockIsReleasedAfterSIGKILL` y `TestReservationKernelLockIsReleasedAfterSIGKILL`: un proceso mantiene el lock, un segundo proceso recibe `ErrStorageLocked`, el primero recibe SIGKILL y un nuevo proceso recupera el lock.

## Interpretación y límites / Interpretation and limits

1. **Una caída de proceso no es una pérdida de energía.** `os.Exit` y SIGKILL terminan el proceso, pero el kernel y su page cache continúan vivos. Que una línea escrita antes de `Sync()` sea visible después del reinicio del proceso no demuestra que sobreviviría a un corte eléctrico, kernel panic, reset de VM o pérdida de caché del dispositivo.
2. Una escritura parcial deja una cola que el lector actual rechaza de forma fail-closed. La suite comprueba que el prefijo anterior permanece intacto, pero **no implementa reparación automática ni truncado automático** de la cola incompleta.
3. Los fallos de escritura corta y `Sync()` se inyectan mediante wrappers de test. No son fallos físicos del controlador, filesystem ni hardware.
4. El rollback ante error de `Sync()` es un intento compensatorio (`Truncate` + nuevo `Sync()`). La suite prueba el caso recuperable en que la sincronización posterior del rollback funciona; no prueba un disco que rechaza permanentemente `Sync()` o `Truncate()`.
5. Los tests de muerte abrupta se ejecutan en procesos separados pero en el mismo host y filesystem local de CI. No prueban hosts separados, NFS, almacenamiento distribuido, particiones ni semánticas de persistencia específicas de hardware.
6. No se afirma consenso, quorum, HA, multi-writer, failover universal ni tolerancia a pérdida eléctrica.

## Resultado esperado / Expected behavior

- Una cola JSON parcial se rechaza; el runtime no inventa ni confirma un registro incompleto.
- Una escritura que falla y cuyo rollback tiene éxito no deja mutación confirmada; el mismo registro/oferta puede reintentarse.
- Una línea completa visible después de una muerte de proceso puede recuperarse idempotentemente, pero solo `Sync()` exitoso proporciona el límite de durabilidad que el adaptador pretende garantizar bajo las premisas del sistema operativo y filesystem.

## English summary

A partial append is rejected without changing the previously durable prefix. Injected short writes and recoverable sync failures are rolled back and can be retried. SIGKILL releases the same-host kernel locks. A process exit after a complete write but before `Sync()` only demonstrates visibility after process restart while the same kernel remains alive; it is not evidence of power-loss durability.
