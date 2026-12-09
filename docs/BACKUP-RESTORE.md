# PER store backup and restore

The runtime exposes a logical, verified backup API for `IPFSStore`:

- `ExportBackup(ctx, writer)` exports a consistent view of the complete datastore.
- `RestoreBackup(ctx, reader)` restores into a newly initialized, otherwise-empty `IPFSStore`.

The archive contains the exact datastore key/value set, including CID blocks, pins,
entity heads, the RootCID index, private-block metadata, outbox message indexes,
and mutable outbox state (leases, attempts, retry scheduling, errors and acknowledgements).
It is not a JSON export of an application's current entity state and does not discard
causal history.

## Export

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

The caller is responsible for durable storage of the resulting file and for protecting
it. Archives may contain application data and private ciphertext; encrypt them at rest
and restrict access according to the application's data classification.

## Restore

Restore into a fresh path. Do not restore over an active or non-empty store.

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

Before modifying the destination, restore verifies the archive checksum and every
content-addressed block, loads it into a temporary isolated PER store, and validates
RootCID histories, commit chains, record/evidence integrity, outbox envelopes and
message indexes. It then writes the verified entries to the empty destination and
performs a final verification there.

## Operational boundaries

- This is a full logical export, not an incremental backup.
- Export is serialized against PER datastore mutations by the store's write lock.
- A successful export is not a substitute for periodically testing restoration.
- Restore refuses a destination containing anything beyond the initial PER schema marker.
- Restore does not merge histories, resolve forks, or grant new custody authority.
- The archive SHA-256 protects the serialized payload; CIDv1/SHA-256 checks protect
  individual content blocks. Neither mechanism encrypts the archive or authenticates
  the operator who created it.
- The caller must close the destination store and ensure no other process is using
  its Pebble path before restoring.
