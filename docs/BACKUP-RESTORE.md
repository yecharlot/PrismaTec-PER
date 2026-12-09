# Backup y restauración del almacén PER / PER store backup and restore

## Español

El runtime expone una API de backup lógico y verificado para `IPFSStore`:

- `ExportBackup(ctx, writer)` exporta una vista consistente del datastore completo.
- `RestoreBackup(ctx, reader)` restaura en un `IPFSStore` recién inicializado y vacío, salvo el marcador de esquema.

El archivo conserva los pares clave/valor exactos, incluidos bloques CID, pins, cabezas de entidades, índice RootCID, metadatos de bloques privados, índices de mensajes outbox y su estado mutable: leases, intentos, programación de reintentos, errores y acuses. No es una exportación JSON del estado actual de una aplicación y no descarta la historia causal.

### Exportar

```go
file, err := os.Create("per-backup.json")
if err != nil {
    return err
}
manifest, err := store.ExportBackup(ctx, file)
closeErr := file.Close()
if err != nil {
    return err
}
if closeErr != nil {
    return closeErr
}
log.Printf("backup entries=%d sha256=%s", manifest.EntryCount, manifest.SHA256)
```

La aplicación debe almacenar el archivo de forma duradera y protegerlo. Puede contener datos de aplicación y ciphertext privado; debe cifrarse en reposo y restringirse su acceso según la clasificación de datos de la aplicación.

### Restaurar

Restaurar en una ruta nueva. No restaurar sobre un almacén activo o no vacío.

```go
file, err := os.Open("per-backup.json")
if err != nil {
    return err
}
defer file.Close()

restored, err := per.OpenIPFSStore("/var/lib/my-app/per-restored")
if err != nil {
    return err
}
defer restored.Close()

manifest, err := restored.RestoreBackup(ctx, file)
if err != nil {
    return err
}
log.Printf("restored entries=%d sha256=%s", manifest.EntryCount, manifest.SHA256)
```

Antes de modificar el destino, la restauración verifica el checksum del archivo y cada bloque direccionado por contenido, carga el contenido en un almacén PER temporal y aislado, y valida historias RootCID, cadenas de commits, integridad de registros/evidencias, envelopes outbox e índices de mensajes. Solo entonces escribe las entradas verificadas en el destino vacío y realiza una verificación final.

### Límites operativos

- Es una exportación lógica completa, no un backup incremental.
- La exportación se serializa frente a las mutaciones del datastore mediante el lock del almacén.
- Un backup exitoso no sustituye las pruebas periódicas de restauración.
- La restauración rechaza cualquier destino que contenga algo más que el marcador inicial del esquema PER.
- No mezcla historias, resuelve forks ni concede nueva autoridad de custodia.
- El SHA-256 protege el payload serializado; CIDv1/SHA-256 verifica cada bloque. Ninguno cifra el archivo ni autentica al operador que lo creó.
- La aplicación debe cerrar el almacén de destino y garantizar que ningún otro proceso esté usando su ruta Pebble antes de restaurar.

## English

The runtime exposes a verified logical backup API for `IPFSStore`:

- `ExportBackup(ctx, writer)` exports a consistent view of the complete datastore.
- `RestoreBackup(ctx, reader)` restores into a newly initialized `IPFSStore` containing nothing beyond its schema marker.

The archive preserves the exact key/value pairs, including CID blocks, pins, entity heads, the RootCID index, private-block metadata, outbox message indexes, and mutable outbox state: leases, attempts, retry scheduling, errors, and acknowledgements. It is not a JSON export of an application's current state and does not discard causal history.

### Export

The Go example above writes the archive and returns a manifest containing the entry count and SHA-256 digest. The caller is responsible for durable storage and protection of the resulting file.

Archives may contain application data and private ciphertext. Encrypt them at rest and restrict access according to the application's data classification.

### Restore

Restore into a fresh path. Never restore over an active or non-empty store. The Go example above opens a new PER store and passes the archive reader to `RestoreBackup`.

Before modifying the destination, restore verifies the archive checksum and every content-addressed block, loads the contents into a temporary isolated PER store, and validates RootCID histories, commit chains, record/evidence integrity, outbox envelopes, and message indexes. Only then does it write the verified entries to the empty destination and perform a final verification.

### Operational boundaries

- This is a full logical export, not an incremental backup.
- Export is serialized against PER datastore mutations by the store's write lock.
- A successful export is not a substitute for periodically testing restoration.
- Restore refuses a destination containing anything beyond the initial PER schema marker.
- Restore does not merge histories, resolve forks, or grant new custody authority.
- The archive SHA-256 protects the serialized payload; CIDv1/SHA-256 checks protect individual content blocks. Neither mechanism encrypts the archive or authenticates its operator.
- The caller must close the destination store and ensure no other process is using its Pebble path before restoring.
