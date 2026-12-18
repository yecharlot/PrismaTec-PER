# Backup y restauración del almacén PER / PER store backup and restore

## Español

IPFSStore expone backup lógico completo y restauración verificada:

- ExportBackup(ctx, writer) exporta una vista consistente del datastore.
- RestoreBackup(ctx, reader) restaura en un almacén nuevo y vacío, salvo el marcador de esquema.

El archivo conserva los pares clave/valor: bloques CID, pins, cabezas de entidades, índice RootCID, metadatos privados, índices de mensajes Outbox y estado mutable del Outbox (leases, intentos, reintentos, errores y acuses). No es un snapshot de la memoria activa y no elimina historia causal ni bloques antiguos retenidos.

### Tamaño del backup

El backup es lógico y completo. Incluye también bloques fijados que ya no sean referenciados por la cabeza actual, por ejemplo estados Outbox anteriores. Por ello, su tamaño puede ser mayor que el estado activo de la entidad. No es incremental ni una operación de compactación/GC.

### Exportar y restaurar

Usar las API Go ExportBackup y RestoreBackup del runtime. Restaurar siempre en una ruta nueva y vacía; nunca sobre un almacén activo o no vacío.

Antes de modificar el destino, Restore verifica el checksum, cada bloque direccionado por contenido, las historias RootCID, cadenas de commits, integridad de registros/evidencias, envelopes Outbox e índices. Solo después escribe las entradas verificadas y realiza una comprobación final.

### Seguridad y límites

- Cifrar el archivo en reposo y restringir acceso: puede contener datos de aplicación y ciphertext privado.
- SHA-256 del archivo y CIDv1 de bloques verifican integridad; no cifran el backup ni autentican a su operador.
- La exportación es completa, no incremental.
- No mezcla historias, resuelve forks ni concede autoridad de custodia.
- Realizar restauraciones de prueba periódicas.
- Cerrar el almacén y asegurar que ningún proceso use la ruta Pebble antes de restaurar.

## English

IPFSStore exposes a full logical backup and verified restore. The archive preserves key/value pairs: CID blocks, pins, entity heads, RootCID index, private metadata, Outbox message indexes, and mutable Outbox state (leases, attempts, retry scheduling, errors and acknowledgements). It is not an active-memory snapshot and does not discard causal history or previously retained blocks.

The archive includes pinned blocks that may no longer be referenced by the current entity head, such as older Outbox state versions. It can therefore be larger than active entity state. It is a full logical export, not an incremental backup or compaction/GC operation.

Restore only into a fresh empty path. It verifies the archive checksum, each content-addressed block, RootCID histories, commit chains, record/evidence integrity, Outbox envelopes and message indexes before writing verified entries.

Encrypt the archive at rest and restrict access. SHA-256 and CIDv1 provide integrity checks, not encryption or operator authentication. Test restores periodically. Restore does not merge histories, resolve forks or grant custody authority.
