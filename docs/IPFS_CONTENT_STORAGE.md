# IPFS Content Persistence

## Architectural alignment

This implementation carries forward two existing repository patterns:

- **PrismaTec-Core:** immutable local blocks addressed by IPFS CIDv1/raw/SHA-256, with every read re-hashing the bytes to verify the identifier.
- **AlsetOS:** IPFS datastore abstractions and a durable Pebble-backed datastore for persistent node state and Kademlia DHT state.

PER combines them without introducing a relational persistence model.

## Identifier separation

| Identifier | Meaning | Changes on evolution? |
|---|---|---|
| `RootCID` | Stable conceptual identity of the entity | No |
| `NodeID` | Current custody identity | May change |
| `PeerID` | Transport endpoint identity | May change |
| `Version` | Causal evolution sequence | Yes |
| `ContentCID` | CID of the immutable record block | Yes |
| `OutboxCID` | CID of the immutable delivery envelope | Yes |
| `CommitCID` | CID of the commit manifest | Yes |

A RootCID is never overwritten by a version CID. The entity head is only a mutable lookup pointer to the newest CommitCID.

## Block and commit layout

The datastore stores:
- `/ipfs/blocks/<CID>`: immutable bytes.
- `/ipfs/pins/<CID>`: retention marker.
- `/per/entities/<root-key>/head`: current CommitCID.
- `/per/outbox/state/<message-key>`: CID of the latest immutable outbox-state block.
- `/per/outbox/id/<message-key>`: immutable message-ID index.
- `/per/entities/roots`: index of RootCIDs known to this local node.

Each commit manifest contains RootCID, Version, PreviousCommitCID, ContentCID, OutboxCID and creation time. Following PreviousCommitCID reconstructs the causal chain.

## Atomic durability boundary

`PersistWithOutbox` stages the record block, outbox block, commit manifest, pin markers, message-ID index and new entity head in one Pebble batch. The datastore is opened with `pebble.Sync`, so a successful commit requests WAL synchronization before returning.

A crash before the batch commit leaves the previous head visible. A successful batch makes the new head and all blocks it references visible together. Immutable blocks make retries idempotent by CID; duplicate transition IDs are rejected by the message-ID index.

Outbox claim, acknowledgement and retry each create a new immutable state block and move that message's state pointer in a durable batch. The message payload itself never changes.

## Usage

```go
store, err := per.OpenIPFSStore("./data/per-ipfs")
if err != nil {
    return err
}
defer store.Close()

config := per.Config{
    Identity: identity,
    Authority: authority,
    Initial: initialMemory,
    Authenticator: authenticator,
    Persister: store,
    Outbox: store,
}

entity, err := per.RecoverEntity(ctx, config)
if err != nil {
    return err
}
// For a new entity with no commit history, use per.NewEntity(config).
```

## Explicit network boundary

This store is the durable local CID block layer. It does not claim that a local Pebble datastore is itself a distributed IPFS network. Kademlia provider announcements, peer discovery and block exchange must be supplied by the libp2p peer layer inherited from AlsetOS/PrismaTec-Core. PER's current `Replicator` port remains the transport boundary until that adapter is integrated and tested.

## Operational constraints

- One process owns a given Pebble datastore path. A second process must not open the same path concurrently.
- Independent nodes use independent stores; synchronization occurs over peer protocols, not by sharing the local datastore directory.
- Blocks are pinned by retention markers; garbage collection is intentionally not implemented.
- Commit history is append-only. Checkpointing/compaction can be added later without changing RootCID or the CID identity of existing blocks.
- Delivery remains at-least-once. Receivers deduplicate by stable outbox ID or evidence hash.
