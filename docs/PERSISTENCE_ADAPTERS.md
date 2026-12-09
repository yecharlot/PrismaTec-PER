# PER Persistence Adapter Contract

## Purpose

PrismaTec-PER owns identity, authority, transition validation, causal evidence,
and recovery semantics. A persistence provider owns durable representation and
storage mechanics only. Changing a provider must not change a RootCID, grant
custody, or authorize a transition.

The public boundary is `runtime.PersistenceStore`. It composes the existing
PER contracts rather than replacing their semantics:

- `AtomicOutboxPersister`: record, outbox envelope, and entity head share one
  atomic commit point.
- `OutboxStore`: durable claims, leases, acknowledgements, and retries.
- `RecordLoader`: complete ordered history for recovery.
- `ContentBlockStore`: immutable CID-addressed blocks with verification.
- `PrivateBlockStore`: RootCID/namespace-scoped private block metadata.
- `VerifiedBackupStore`: semantic export and restore.
- `AOSDefinitionBlockStore`: immutable LISPAI-AOS definition blocks.
- `EvidenceBlockVerifier`: Core belief and cognitive evidence block validation.
- `CapabilityRevocationRepository`: durable capability revocation state.
- `EntityManifestStore`: entity manifest and verified DAG installation.
- `PersistenceCapabilityProvider`: explicit guarantees.
- `io.Closer`: release local files, connections, and transport resources.

## Provider selection

Applications create a registry at their composition root:

```go
registry := per.NewDefaultPersistenceRegistry()
store, err := registry.Open(ctx, per.PersistenceConfig{
    Provider:  "native", // empty also selects native
    LocalPath: "/var/lib/my-app/per",
})
if err != nil {
    return err
}
defer store.Close()
```

An application can register an external implementation without changing PER:

```go
registry.Register("cloudflare", cloudflare.Open)
registry.Register("supabase", supabase.Open)
store, err := registry.Open(ctx, per.PersistenceConfig{
    Provider: "cloudflare",
    Endpoint: os.Getenv("PER_STORE_URL"),
    Token:    os.Getenv("PER_STORE_TOKEN"),
})
```

Provider packages are intentionally not imported by the PER core module.
Applications choose which provider packages to compile and register. An empty
provider name means `native`; unknown names fail closed.

## Mandatory guarantees

The registry refuses a store that does not declare all runtime requirements:

1. Durable writes.
2. Atomic transition + outbox commit, scoped to the complete store or one RootCID.
3. Content-addressed blocks and CID verification on reads/writes.
4. Complete ordered entity history recovery.
5. Durable outbox leasing and lease-owner validation.
6. Private block isolation.
7. Verified backup and restore.
8. LISPAI-AOS definition storage and cognitive evidence verification.
9. Durable capability revocation state.
10. Entity manifest and DAG installation.

`CrossRootAtomicity` is reported separately. It is not required for a single
entity transition and must never be inferred from per-store or per-RootCID
atomicity. No capability declaration implies consensus, leader election, or
fork resolution.

A provider must report the narrowest atomicity scope it can actually guarantee.
For example, a remote object-per-RootCID design may report `root`; a single
Pebble datastore batch may report `store`.

## Failure and security rules

- A successful `PersistWithOutbox` means all referenced content and the new
  head are durable. An error must not advance the visible head.
- Remote adapters must use request contexts, bounded timeouts, idempotent
  commit identifiers, and fail closed when durable confirmation is unavailable.
- A local cache is allowed only when it is reconstructible and is never
  acknowledged as the source of truth.
- Tokens and credentials belong in environment/secret management. Never log
  `PersistenceConfig.Token` or provider options containing secrets.
- Private block access must enforce RootCID and namespace boundaries.
- Backup/restore is a PER semantic operation; provider snapshots alone do not
  replace CID, history, and outbox verification.

## Conformance

Every adapter must run the same behavioral contract tests for atomic commits,
CID round trips, corruption rejection, private block isolation, ordered
recovery, outbox lease ownership, and verified backup/restore. Provider-specific
integration tests should run against the actual remote service. Declaring
capabilities is not a substitute for these tests.

The native IPFS/Pebble implementation is the default adapter. Cloudflare,
Supabase, PostgreSQL, S3-compatible stores, and other providers are separate
modules that must satisfy this contract before production selection.

## Migration boundary still pending

The peer block exchange, private peer block exchange, entity event
replicator, and GossipSub revocation bus now consume narrow persistence
interfaces instead of concrete `*IPFSStore` values. The native implementation
satisfies these ports through the existing methods; no provider-specific SDK is
imported into the runtime.

`EntitySync` remains the principal migration boundary. Its current DAG
installation path uses the native datastore batch directly to atomically install
blocks and the RootCID locator. That operation must become an explicit
provider-level atomic installation contract before a remote adapter can support
entity recovery and publication end-to-end. The registry therefore validates
the core persistence contract, but does not yet claim complete provider
substitution across entity synchronization.
