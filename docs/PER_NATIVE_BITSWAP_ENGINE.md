# PER Native Bitswap Engine

## Decision

PER will own a first-party Bitswap engine implemented in Go. The engine will speak the public IPFS Bitswap wire protocol; it will not invent a PER-only replacement protocol and call it Bitswap. Kubo is not a runtime dependency.

The first-party implementation owns lifecycle, resource limits, peer policy, public/private isolation, scheduling, telemetry, and integration with PER's content store. It reuses the existing libp2p host. It does not delegate the exchange engine to a Kubo daemon.

## Compatibility target

The initial wire target is Bitswap 1.2.0 (/ipfs/bitswap/1.2.0), including protobuf wantlists, CID-prefix payload blocks, HAVE/DONT_HAVE presences, and unsigned-varint length-delimited messages. The codec is isolated from the exchange engine so later protocol versions can be negotiated and tested independently.

Bitswap 1.0.0 and 1.1.0 are not claimed by the initial codec. They require explicit version-specific wire behavior and interoperability tests before those protocol IDs are advertised.

## PER authority boundary

Bitswap transports public content-addressed blocks. It does not decide whether an organism is legitimate, who owns it, whether a RootCID transition is authorized, or whether a private block may be disclosed.

- PER validates entity identity, signed commits, custody, authorization, privacy labels, and RootCID evolution.
- The public Bitswap blockstore view exposes only blocks explicitly classified as public.
- Private blocks are never announced, answered through HAVE, or served through Bitswap.
- A received block is untrusted until its CID and expected codec/hash are verified; it is not activated merely because Bitswap delivered it.
- Signed organism manifests and ANS remain PER's discovery/authority layer; public IPFS provider routing discovers block providers. They are different namespaces and responsibilities.
- Pulse remains a control-plane wakeup/advisory mechanism. It is not a Bitswap message transport.

## Planned internal components

1. Wire codec — bounded protobuf and unsigned-varint framing, protocol-version aware.
2. Peer session manager — bounded per-peer wantlists, HAVE/BLOCK requests, cancellation, deadlines, retries, and disconnect cleanup.
3. Exchange scheduler — fairness, priorities, bounded queues, byte budgets, and backpressure.
4. Public block server — serves only blocks passing PER's public-export policy.
5. Public block client — validates returned CID bytes before local persistence; rejects malformed, oversized, or unsolicited payloads.
6. Provider routing adapter — uses public IPFS content routing when configured; remains separate from PER ANS.
7. PER blockstore adapter — maps public blocks to IPFSStore without exposing private namespaces or bypassing durability.
8. DAG recovery coordinator — traverses and validates the complete signed PER manifest/commit graph, not just one root block.

## Resource and security limits

- One caller-owned libp2p host; never create a second host for Bitswap.
- Per-message maximum 4 MiB; per-block maximum 2 MiB for interoperability.
- Explicit caps on wantlist entries, payload count, provider count, pending bytes, peer queues, and concurrent workers.
- Every stream and operation has a deadline and cancellation path.
- Malformed peer input is rejected without crashing the node.
- Public/private classification is enforced at both provider announcement and block-serving boundaries.
- No block is trusted based on provider identity or transport success; verify its CID.
- Shutdown must cancel sessions, close streams, stop workers, and release resources deterministically.

## Implementation status

- `runtime/bitswap_wire.go`: bounded first-party Bitswap 1.2.0 protobuf codec and unsigned-varint framing.
- `runtime/bitswap_engine.go`: bounded message-oriented client/server on the caller-owned libp2p host, using short-lived request/response streams and per-peer pending-response dispatch keyed by CID; public raw/SHA-256 CID validation; CID-checked block responses; bounded concurrent provider attempts; outbound and inbound streams are canceled/reset and drained during shutdown; private blocks are neither served nor advertised through HAVE/DONT_HAVE.
- `runtime/bitswap_scheduler.go`: bounded outbound worker pool with per-peer round-robin fairness, highest-priority-first dispatch within each peer, FIFO ordering for equal priorities, queued-request cancellation, deterministic close, and a queue cap of 8× configured workers (maximum 256 queued messages). Queue saturation returns `ErrCommunicationQueueFull`.
- `runtime/public_ipfs_kademlia.go` and `runtime/public_ipfs_provider_routing.go`: standard public Amino DHT provider routing, opt-in default bootstrap peers, dedicated synchronous Pebble DHT metadata store, and PER private-CID disclosure guards.
- `NewEntitySyncWithNativeBitswap` wires the engine and public DHT into atomic EntitySync DAG recovery. Public Bitswap is attempted first; the existing PER block-exchange protocol remains the fallback. Custody authorization, manifest verification, DAG validation, and atomic installation remain unchanged.
- `NativeBitswapFetcher` adapts the engine to `AdaptivePublicBlockFetcher` and selects only providers from a fresh capability probe.
- `runtime/bitswap_engine_test.go`: local two-host exchange, concurrent multi-CID response routing, private-content isolation, and request/shutdown cancellation tests.
- The outbound fairness/priority scheduler is implemented and tested, but persistent per-peer sessions are not yet implemented. The engine still uses short-lived streams per message. HAVE-first optimization, byte-budget accounting, full retry/backpressure policy, and DAG recovery orchestration remain pending.
- Independent Boxo v0.39.0 interoperability tests cover both directions (native PER client to Boxo provider, and Boxo client to native PER provider). A complete EntitySync DAG recovery test disables the provider's PER block-exchange handler, proving the public DHT + native Bitswap path can recover the entity while retaining custody and atomic-install rules.
- Independent-process tests cover DHT-router restart persistence and full provider OS-process restart with persisted Ed25519 identity and Pebble DHT state; after restart the provider does not call `Provide` again, and a cold consumer discovers and fetches the block.
- Adversarial tests reject a payload whose bytes do not match the requested CID. A stale-provider test confirms a provider record whose peer has disappeared is not treated as reachable or Bitswap-capable.
- Scheduler tests cover peer round-robin fairness, priority ordering within a peer, bounded queue capacity, and cancellation of queued work. Live public-network participation and Kubo/JS-IPFS coverage remain separate gates.

## Acceptance gates

1. Unit, fuzz, and race tests for all wire encoders/decoders and stream framing.
2. Protocol conformance against the published Bitswap 1.2.0 schema and real Go/JS IPFS peers.
3. Two independent PER nodes exchange a public block without Kubo running.
4. PER interoperates bidirectionally with independent Boxo and Kubo/JS-IPFS nodes using standard Bitswap.
5. Private blocks cannot be discovered, announced, requested, or served through public Bitswap.
6. Malicious peers (wrong CID, oversized payload, malformed protobuf, unsolicited blocks, repeated requests) cannot corrupt state or exhaust bounded resources.
7. Complete DAG recovery validates signed PER commits and RootCID transitions across process restart.
8. Shutdown, reconnect, peer churn, network partition, and retry tests pass under the race detector.
9. Benchmarks measure the actual exchange path, including durable writes, not only codec throughput.

Do not mark PR #34 complete or merge it until the relevant gates are met.