# Durable Outbox over IPFS Content-Addressed Storage

## Purpose

PER commits each transition as immutable content-addressed blocks. The record block, outbox envelope block, commit manifest and new entity head are written in one Pebble atomic write batch. Remote replication runs asynchronously through `OutboxDispatcher`.

## Commit protocol

1. `RequestTransition()` authenticates the actor, checks authority and expected version, executes against an isolated draft, evaluates invariants, and creates causal evidence.
2. It builds an `OutboxMessage` with a stable ID derived from `RootCID` and `TransitionRequest.ID`.
3. `IPFSStore.PersistWithOutbox()` serializes the record and envelope, computes CIDv1/raw/SHA-256 identifiers, and stages both blocks plus a new commit manifest.
4. The manifest references the previous commit CID, the record `ContentCID`, and the outbox message CID. The batch also moves the entity head pointer and updates the message-ID index.
5. The Pebble batch commits with synchronous durability. The head pointer is the visibility/commit point: no new entity version is visible unless the record, envelope, manifest, and indexes are committed together.
6. Only after the store returns successfully does the entity update its in-memory state.
7. On restart, `RecoverEntity(ctx, config)` follows the commit-CID chain, verifies every block CID, then checks version continuity, predecessor hashes, state hashes, evidence hashes, and configured invariants.
8. The outbox dispatcher resumes unacknowledged messages. Lease and retry state are also represented by immutable CID blocks, with a mutable pointer to the latest state block.

## Identity and content identifiers

- `RootCID` is the stable conceptual identity of the entity. It is not replaced when the entity evolves.
- `Version` is the causal sequence number.
- `ContentCID` identifies the immutable record block for one version.
- `OutboxCID` identifies the immutable delivery envelope.
- `CommitCID` identifies the immutable manifest joining the record, outbox and previous commit.

The mutable head pointer is only an index to the latest commit; it is not the entity's identity and does not replace content addressing.

## Delivery guarantees

- Delivery is **at least once**, not exactly once. A process can crash after remote publication and before acknowledgement.
- Consumers must deduplicate by `OutboxMessage.ID` or `Evidence.Hash`.
- When `EntityEventReplicator` decorates the publisher, a successful downstream replication followed by a failed GossipSub publish causes the dispatcher to retry the outbox message. The downstream `Replicator` must therefore be idempotent; immutable CID publication is naturally repeatable. Head hints may be duplicated and are not durable delivery records.
- `Claim` persists a lease before returning the message. An earlier unacknowledged sequence blocks later messages for the same RootCID.
- Expired leases can be reclaimed after restart. `Ack` and `Retry` reject expired or foreign leases.
- Retry changes only the outbox-state block and its pointer; it never creates a new entity transition.

## Storage substrate and limits

`IPFSStore` uses:
- `go-cid` and `go-multihash` for CIDv1/raw/SHA-256 identifiers, matching PrismaTec-Core.
- `go-datastore` and `go-ds-pebble` for durable local storage, matching the IPFS datastore substrate used by AlsetOS.
- Pebble synchronous batches for the durable local commit boundary.

The Pebble backend is opened by one process at a time. Multiple dispatch workers within that process are serialized by the store; independent nodes use independent local stores. Do not share one Pebble path as a network-filesystem database.

## Network boundary

PER does not embed or operate a Kademlia DHT. The application supplies a libp2p host and a `routing.ContentRouting` implementation. `PeerBlockExchange` uses that routing boundary for provider discovery and transfers blocks over PER's own libp2p stream protocol; it is not Bitswap.

`EntitySync` publishes a RootCID locator and a manifest, then transfers the commit, record and outbox DAG. The receiving node verifies content CIDs and causal continuity before installing the entity head atomically. The current entity-sync integration test uses deterministic test routing between independent libp2p hosts and Pebble stores. A live multi-host Kademlia bootstrap/provider-discovery integration test remains outstanding.

`EntitySync` signs its entity manifest with the serving libp2p host identity and verifies that the signer PeerID matches the connected provider. This authenticates the transport identity that issued the manifest; it does not authorize that peer to custody a RootCID. Applications handling untrusted peers must construct `EntitySync` with `NewEntitySyncWithCustodyAuthorizer` and an explicit `CustodyAuthorizer`. The compatibility constructor `NewEntitySync` does not enforce that policy.

Private content uses encrypted blocks and `ContentCapability` checks scoped to the requester PeerID, RootCID, namespace, exact CID, operation, validity interval, and issuer signature. The private block exchange enforces authorization before serving ciphertext. Key envelopes are implemented, but their authenticated transport and delivery remain application responsibilities. Do not send plaintext secrets or key material through the public block exchange.

`EntityEventBus` can publish signed head hints and signed capability revocations over PER-specific GossipSub topics. Revocations are stored durably and periodically replayed from the local store; GossipSub itself is not a durable queue and does not guarantee delivery to offline peers. Head hints are advisory; authoritative state is recovered through `EntitySync` and custody authorization. The event relay may cause the outbox publisher to be invoked again after a hint-publication failure, so downstream replication must be idempotent.

The outbox is not consensus, leader election, conflict resolution, or exactly-once transport. Multi-writer ownership and conflicting concurrent histories require a separate governance protocol.
