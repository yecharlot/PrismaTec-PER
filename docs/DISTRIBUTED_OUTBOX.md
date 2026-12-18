# Durable Outbox

## Purpose

PER commits a causal entity transition and its delivery envelope atomically, then publishes asynchronously. The Outbox guarantees durable retry state and at-least-once delivery; it does not guarantee exactly-once effects.

## Commit protocol

1. RequestTransition authenticates the actor, checks authority, capability, expected version and invariants, executes an isolated draft, and creates causal evidence.
2. It creates an OutboxMessage with a deterministic ID derived from RootCID and TransitionID.
3. IPFSStore.PersistWithOutbox validates the Record and envelope.
4. The Record is serialized to a CID block.
5. The implementation assigns the Record to message.Record, serializes the complete envelope, and stores a second CID block. The Record payload is therefore duplicated inside the envelope in the current implementation.
6. A commit manifest links the previous commit, Record CID, Outbox CID, RootCID and version.
7. Pins, message-ID index, optional cognitive/AOS blocks and the new entity head are committed in one datastore batch.
8. Only after persistence succeeds does the entity update active memory.
9. OutboxDispatcher claims pending messages with leases and calls the configured Replicator.
10. Ack or Retry stores a new immutable Outbox-state block and moves the state pointer.

## Storage implications

- Record and envelope are distinct CID blocks; content addressing does not eliminate the nested Record copy because the envelope bytes differ.
- The immutable commit chain is retained to support causal recovery.
- Each Outbox state transition (claim, retry, ack) writes a new state block. The pointer identifies the latest state, but prior state blocks are not garbage-collected.
- Pin markers preserve blocks. There is no implemented unpin/GC policy.
- Storage therefore grows with transition history, envelope copies and delivery-state changes. High retry/lease churn can add retained state blocks even when the entity version does not change.

Actual size depends on Record fields, JSON payload, cognitive/AOS attachments, key lengths, Pebble overhead and delivery activity.

## Delivery semantics

- At-least-once delivery: a crash after publish but before Ack can redeliver.
- Consumers deduplicate by OutboxMessage.ID or Evidence.Hash.
- FIFO is preserved per RootCID while an earlier message is leased or pending.
- Expired leases can be reclaimed after restart.
- Ack and Retry validate lease ownership and expiry.
- Retry changes Outbox state only; it does not create an entity transition.

## Storage and transport boundaries

Pebble is the native local durable store. Cloudflare DO SQLite can serve as a remote datastore through the Go adapter. Mirror commits to Cloudflare first and Pebble second; a replica failure after remote success is a partial mirror outcome, not a rollback of the remote commit.

The dispatcher uses a Replicator port. libp2p block exchange, DHT discovery, GossipSub event hints and complete EntitySync are separate network capabilities. GossipSub is not a durable queue.

## Explicit limits

The Outbox is not consensus, leader election, conflict resolution, exactly-once delivery or a global ordering service. There is no current garbage collection of superseded Outbox-state blocks.
