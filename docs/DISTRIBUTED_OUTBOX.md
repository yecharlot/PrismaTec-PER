# Durable Transactional Outbox and Recovery

## Purpose

PER commits a transition record and its outbound delivery envelope through one atomic persistence boundary. Remote replication is performed asynchronously by one or more dispatchers. This repository provides a durable SQLite implementation in addition to the storage contracts.

## SQLite adapter

`runtime.SQLiteStore` implements `Persister`, `AtomicOutboxPersister`, `OutboxStore`, and `RecordLoader` over the same SQLite database. It creates two tables:

- `per_records`: immutable transition records keyed by RootCID and version.
- `per_outbox`: durable delivery envelopes, attempts, retry schedule, lease ownership, and acknowledgement.

Create one database handle and use the same store for both entity persistence and outbox dispatch:

```go
db, err := sql.Open("sqlite", "file:per.db?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
if err != nil { return err }
store, err := per.NewSQLiteStore(ctx, db)
if err != nil { return err }

entity, err := per.NewEntity(per.Config{
    Identity: identity,
    Authority: authority,
    Initial: initialState,
    Authenticator: authenticator,
    Persister: store,
    Outbox: store,
})
```

The SQLite driver is registered by the runtime package. The caller owns and must close `db`. Keep both tables in this database; splitting them across databases breaks the atomic commit guarantee. WAL plus a busy timeout is recommended when multiple processes share a local SQLite database. SQLite is appropriate for a single host/shared local durable volume, not a substitute for a multi-host database cluster.

## Commit and recovery protocol

1. `RequestTransition()` authenticates the actor, checks authority and expected version, executes against an isolated draft, evaluates invariants, and creates causal evidence.
2. It builds an `OutboxMessage` whose stable ID is derived from `RootCID` and `TransitionRequest.ID`.
3. `SQLiteStore.PersistWithOutbox()` inserts the immutable record and outbox row in one SQL transaction. A successful return means both are committed; a failed transaction commits neither.
4. Only after that operation succeeds does the process update its in-memory state.
5. On restart, call `RecoverEntity(ctx, config)`. It reloads the full ordered record history, validates sequence continuity, predecessor hashes, state hashes, evidence hashes, and configured invariants, then reconstructs version, memory, and evidence history.
6. Start an `OutboxDispatcher` with the same `SQLiteStore`. Unacknowledged messages remain available; expired leases can be reclaimed.

## Delivery guarantees

- Delivery is **at least once**, not exactly once. A process can crash after remote publication and before acknowledgement.
- Consumers must deduplicate by `OutboxMessage.ID` or `Evidence.Hash`.
- `Claim` atomically leases ready rows and prevents a later sequence for one RootCID from passing an earlier unacknowledged sequence. Different RootCIDs can progress independently.
- `Ack` and `Retry` reject expired or foreign leases.
- A retry retains the original message ID and payload. It never creates a new transition.

## Operational boundaries

- SQLite serializes writers. Configure WAL and `busy_timeout` for concurrent processes on one host. Handle transient SQLITE_BUSY errors with caller-level retry/backoff.
- Do not place a SQLite database on an unreliable network filesystem or assume this adapter provides multi-host consensus.
- Back up the database as one consistent unit. Records and outbox are coupled by the same transaction.
- The adapter does not implement leader election, multi-writer conflict resolution, consensus, or exactly-once transport.
- The in-memory test store remains suitable for unit tests only; it is not durable.

## Explicit non-goals

The outbox bridges a local atomic commit to retryable remote delivery. It is not a consensus protocol, leader-election mechanism, conflict-resolution algorithm, or exactly-once transport. Multi-writer ownership and conflicting concurrent histories require a separate governance/consensus design.
