# Pulse ↔ Bitswap Compatibility Contract

Status: implementation contract; no existing Pulse or transport behavior changed.
Target branch: `feature/per-native-ipfs-engine`.

## Core distinction

Pulse is PER's identity-directed asynchronous signal mechanism. It is not a block-transfer protocol and must not become one.

Bitswap is the IPFS-compatible data exchange protocol. It requests, advertises availability for, and transfers immutable CID-addressed blocks between peers.

Compatibility is achieved by composing them, not by translating Pulse messages into Bitswap wire messages:

- Pulse remains the control plane: identity-targeted lifecycle hints, wake-ups and reconciliation triggers.
- Bitswap is the data plane: fetches and serves public CID-addressed blocks.
- PER remains the authority plane: validates RootCID, signed manifests, evolution history, custody, capabilities and activation.

## Existing Pulse behavior that must remain unchanged

The current `PulseHub` contract is preserved:

- Identity-targeted `Target`, `Type`, `Data`, `Meta`, `Source`, `Timestamp` and local monotonic `Sequence`.
- Bounded recent log and bounded advisory event channel.
- Recent-ID deduplication, defensive copies and payload size/field limits.
- Local handlers execute outside the hub lock.
- Pulse delivery is advisory; the durable entity DAG remains the source of truth.
- Existing `entity.head.committed` Pulse shape and its deterministic ID are not rewritten.

No block bytes, private payloads, custody tokens or capabilities are placed into Pulse fields.

## Compatibility behavior

A separate optional adapter composes Pulse with a Bitswap exchange:

1. On a validated entity-head Pulse, the adapter treats the Pulse as a wake-up only.
2. It resolves the signed PER manifest/ANS reference using existing PER discovery and custody rules.
3. It obtains the required public block CIDs from the validated manifest/commit DAG.
4. It asks Bitswap to retrieve those CIDs. Bitswap writes through a PER-owned public blockstore adapter backed by the existing `IPFSStore`.
5. Every received block is CID-verified before it is persisted. PER then verifies manifest signature, RootCID continuity, commit versions, evidence and custody before activating the recovered state.
6. On local publication, PER stores the block first, then makes it available to Bitswap and announces provider availability through the configured IPFS-compatible routing component.
7. The existing PER-specific `PeerBlockExchange` remains available as a fallback/compatibility transport. A transport failure must not alter Pulse history or mark an entity as recovered.

The adapter must be opt-in at composition time initially. Existing constructors and default wiring continue to select the current transport until interoperability tests pass.

## Public/private separation

Bitswap is public content exchange. Private blocks must never be served or announced through Bitswap unless a separately reviewed encryption and access-control design proves that only ciphertext is exposed and the metadata leakage is acceptable.

The initial adapter MUST fail closed for blocks marked private by `IPFSStore`. It must not make a private block public merely because a CID is present in a Pulse or a Bitswap wantlist.

## Resource and lifecycle limits

- Reuse the PER node's existing libp2p host; do not create a second host for Bitswap.
- Share connection/resource limits with the rest of PER networking.
- Bound Bitswap worker counts, queued wantlist entries per peer, outstanding bytes per peer, CID size, block size, concurrent requests and provider search duration.
- Use a caller-owned context and deterministic Close; stop Bitswap workers before closing the host or Pebble store.
- Do not create an unbounded goroutine per Pulse. Coalesce duplicate CID fetch requests and cap in-flight work.
- Pulse remains non-blocking/advisory; a slow or unavailable Bitswap peer cannot block committed entity transitions.

## Acceptance tests

1. Existing Pulse tests pass unchanged, including bounded history, duplicate suppression, defensive copies, validation and Close behavior.
2. Existing PER block-exchange and EntitySync tests pass unchanged.
3. A Bitswap-enabled PER node exchanges a public block with an independent standard IPFS/Boxo node in both directions.
4. A Pulse for a new entity head triggers manifest/DAG retrieval through Bitswap, but a forged or stale Pulse cannot authorize the entity.
5. A corrupt provider response never enters the durable store or active entity state.
6. A private CID is neither served nor publicly announced through Bitswap.
7. If Bitswap is disabled, unsupported or unavailable, existing PER block exchange remains usable.
8. Shutdown under cancellation and race detector produces no goroutine leaks, datastore-after-close access or data races.
9. Benchmarks quantify memory, goroutines, connection counts, queued wants and transfer throughput under bounded load.

## Explicit non-goals

- Replacing Pulse with Bitswap.
- Sending Pulse payloads as Bitswap messages.
- Treating Pulse delivery as durable event history or proof of entity evolution.
- Treating Bitswap possession of blocks as proof of custody or authority.
- Making the Bitswap adapter mandatory before fallback and interoperability tests pass.
