# Distributed Transactional Outbox

## Purpose

PER commits a transition record and its outbound delivery envelope through one atomic persistence boundary. Remote replication is performed asynchronously by one or more dispatchers.

## Commit protocol

1. `RequestTransition()` authenticates the actor, checks authority and expected version, executes against an isolated draft, evaluates invariants, and creates causal evidence.
2. It builds an `OutboxMessage` whose stable ID is derived from `RootCID` and `TransitionRequest.ID`.
3. `Persister.PersistWithOutbox(record, message)` MUST insert the entity record and outbox row in the same database transaction. A successful return means both are durable. A failed return must leave neither committed.
4. Only after that atomic operation succeeds does the process update its in-memory state.
5. An `OutboxDispatcher` leases pending messages, publishes the record through `Replicator`, and acknowledges successful delivery. Failed delivery is rescheduled with exponential backoff.

## Delivery guarantees

- Delivery is **at least once**, not exactly once. A process can crash after remote publication and before acknowledgement.
- Consumers must deduplicate by `OutboxMessage.ID` or `Evidence.Hash`.
- `Claim` must atomically lease rows, reclaim expired leases, honor `next_attempt_at`, and return messages in per-`RootCID` sequence order.
- A store must prevent a later sequence for one RootCID from being claimed while an earlier sequence remains pending or leased. Different RootCIDs may be dispatched concurrently.
- `Ack` and `Retry` must verify lease ownership and reject expired or stolen leases.
- A retry must retain the original message ID and payload. It must not create a new transition.

## Storage adapter requirements

The repository defines the contracts, not a database-specific implementation. A production adapter must implement `Persister` and `OutboxStore` over the same durable database/transaction manager. The atomic method must insert the transition record and outbox row in one transaction. Claiming requires row-level locking or an equivalent compare-and-swap lease operation.

A separate in-memory queue is suitable for unit tests only; it does not provide crash durability, cross-process coordination, or distributed guarantees.

## Explicit non-goals

The outbox is not a consensus protocol, leader-election mechanism, conflict-resolution algorithm, or exactly-once transport. It reliably bridges a local atomic commit to retryable remote delivery. Multi-writer ownership and conflicting concurrent histories require a separate governance/consensus design.
