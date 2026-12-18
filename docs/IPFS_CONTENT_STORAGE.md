# IPFS Content-Addressed Persistence

## Scope

IPFSStore is PER's durable local content-addressed persistence engine. Its native backend is a Pebble datastore opened with synchronous write options (pebble.Sync). The name describes the CID/block model; a standalone Pebble directory is not itself a globally distributed IPFS network.

## Identifiers

| Identifier | Meaning | Changes on evolution? |
|---|---|---|
| RootCID | Stable conceptual entity identity | No |
| NodeID | Current custodian | May change |
| PeerID | libp2p transport identity | May change |
| Version | Causal evolution sequence | Yes |
| ContentCID | CIDv1/raw/SHA-256 of a Record block | Yes |
| OutboxCID | CID of the serialized delivery envelope | Yes |
| CommitCID | CID of the commit manifest | Yes |

RootCID is not a version CID. The mutable entity-head key points to the latest CommitCID.

## What is persisted per transition

The current PersistWithOutbox path:

1. Validates the Record and the Outbox envelope's identity, sequence, transition ID and evidence hash.
2. Serializes the Record as JSON and writes it as a CID block.
3. Assigns the Record to message.Record, serializes the complete Outbox envelope, and writes a second CID block. This embeds a second serialized copy of the Record in the envelope.
4. Writes a commit-manifest CID linking RootCID, version, previous CommitCID, ContentCID, OutboxCID and optional cognitive/AOS references.
5. Writes pin markers, message-ID index and the mutable entity-head pointer in the same datastore batch.
6. Persists optional cognitive belief/inference blocks and AOS definition blocks when present.

The commit batch is the atomic visibility boundary. Native Pebble uses synchronous WAL writes. Cloudflare datastore executes each key/value batch inside one SQLite Durable Object transaction. Mirror commits to Cloudflare first and Pebble second; those operations are not one distributed transaction.

## Key layout

- /ipfs/blocks/<CID>: immutable content bytes.
- /ipfs/pins/<CID>: retention marker.
- /per/entities/<root-key>/head: current CommitCID.
- /per/entities/roots: local known-RootCID index.
- /per/outbox/id/<message-key>: message ID to envelope CID.
- /per/outbox/state/<message-key>: pointer to latest immutable Outbox state block.
- /ipfs/private/<CID>: private-block metadata.

Outbox lease, retry and acknowledgement changes serialize a new immutable state block and update the state pointer. Old state blocks remain pinned.

## Deduplication, retention and actual cost

CID addressing deduplicates only byte-identical content at the same key. It does not deduplicate semantically equivalent JSON with different bytes, and it does not remove the duplicate Record embedded in a larger Outbox envelope. Each block also gets a pin key. Current code has no block-unpin/garbage-collection lifecycle.

Consequences:
- Record and envelope duplicate the Record payload.
- Commit manifests, pin keys, indexes and Outbox state pointers add metadata.
- Every lease/ack/retry state version can leave an old immutable block retained.
- Full causal history intentionally grows with the number of transitions.
- Pebble directory size includes engine files and is not equal to logical payload bytes or physical device allocation.

Do not report disk-B/op as write amplification or as useful payload size alone. See docs/STORAGE_AUDIT.md.

## Network boundary

Block storage and peer networking are separate. PER's Go/libp2p process provides DHT discovery and block exchange using configured networking components. Cloudflare DO is a remote key/value persistence service; it is not a libp2p node, Bitswap provider, DHT, relay or consensus service.

## Operational constraints

- One process owns a Pebble path at a time.
- Independent peers use independent local datastores.
- Blocks are retained by pins; garbage collection is not implemented.
- Backup is a logical full-store export; see docs/BACKUP-RESTORE.md.
- Outbox delivery is at least once; consumers deduplicate by stable message ID or evidence hash.
