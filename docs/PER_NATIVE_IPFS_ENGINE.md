# PER-Native IPFS Engine — Architecture Decision

Status: proposed implementation contract
Target: `feature/per-native-ipfs-engine`
Baseline: `main` at the start of this work
Scope: lightweight, autonomous, IPFS-interoperable content networking implemented according to PrismaTec-Core / Alset / PER semantics.

## Decision

PER will not embed or supervise a full Kubo daemon as a required runtime process, and will not fork/reimplement all of Kubo.

PER will own a small native content-networking engine in Go. It will reuse the existing PER persistence, identity, custody, recovery and lifecycle primitives, and reuse established IPFS/libp2p protocol libraries where interoperability requires them.

Kubo remains an optional compatibility/reference node and integration target. `KuboIPFSClient` is an adapter, not the architectural center or a required dependency.

## Existing implementation to preserve

- `IPFSStore`: CIDv1/raw/SHA-256 blocks, Pebble-backed durable local storage, pin markers, entity commit chain, outbox and recovery loading.
- `PeerBlockExchange`: bounded PER-specific peer transfer, CID verification before durable storage, and private-content authorization path.
- `ANSRegistry` / `ANSGlobalDiscovery`: signed PER organism naming metadata and stale-version/fork protections. Global DHT work remains in PR #33 until its process-restart and content integration acceptance tests pass.
- `AutonomousRetention`: local/global block retention and signed retention receipts.
- `RecoverEntity`: verifies ordered records, state/evidence hashes and invariants during reconstruction.
- `KuboIPFSClient`: optional Kubo RPC compatibility adapter; keep its RPC private and authenticated.

## Critical interoperability finding

The current `PeerBlockExchange` protocol is PER-specific (`/prismatec-per/block-exchange/1.0.0`). It is not Bitswap and does not by itself make PER blocks retrievable by ordinary IPFS/Kubo nodes.

The current ANS Kademlia adapter in PR #33 uses the PER protocol namespace (`/prismatec-per`) and is not the public IPFS DHT. These are distinct responsibilities.

Therefore, “IPFS global” acceptance requires actual interoperability with standard IPFS content routing and block exchange (including Bitswap or a verified compatible mechanism), not merely successful transfers between PER peers.

## Lightweight runtime constraints

1. One libp2p host per PER node; share transport, peer store, connection manager, resource manager and lifecycle across networking services.
2. No mandatory Kubo process, gateway, HTTP RPC server, cloud service, or third-party pinning provider.
3. No duplicate local block store: `IPFSStore` remains PER's durable source of local CID blocks and metadata.
4. Reuse existing PER CID validation and storage interfaces. Verify multihash/CID before any fetched bytes enter durable storage.
5. Apply bounded resource policies: connections, streams, concurrent requests, request sizes, provider search, retries, caches and background work.
6. Keep public content exchange and private capability-gated exchange strictly separated. Never announce private blocks as public providers.
7. Use context cancellation and deterministic shutdown. Stop routing/provider workers and close the host before closing the datastore they may access.
8. Persist only the minimum state required for restart and recovery. Provider announcements must be renewable; a DHT record's age setting is not a permanence guarantee.
9. Do not duplicate the IPFS public DHT merely to publish PER names. Reuse a shared host and explicitly separated protocol/record namespaces where safe; validate operational cost before choosing a topology.
10. No consensus or naming authority is delegated to IPFS. PER validates organism identity, RootCID, signed evolution, custody, revocation and recovery legitimacy.

## Target logical flow

1. A PER organism transition is validated and committed by PER.
2. The complete immutable commit/DAG closure is enumerated from the entity manifest and its references (content, previous commits, outbox, cognitive and AOS definition blocks).
3. Every public block is stored locally and CID-verified, then announced through standard IPFS-compatible content routing.
4. The signed ANS record publishes the organism name, RootCID, version/checkpoint and content/manifest reference. Provider locations are hints only.
5. A cold node resolves ANS, discovers providers, fetches the manifest and recursively retrieves the complete required DAG closure.
6. PER verifies every CID, owner signature, RootCID continuity, version chain, evidence hashes, custody authority and invariants before making the organism active.
7. Nodes may retain and re-announce blocks according to local policy. Signed retention receipts report verified local retention; they do not promise future availability.
8. If a required block is unavailable or an authorization chain cannot be verified, recovery stops safely and reports incomplete/untrusted state. It must never invent missing history.

## Acceptance tests before claiming global IPFS recovery

- Standard IPFS/Kubo node can retrieve a public PER block published by the PER-native node, and vice versa.
- A publishes a complete organism DAG; B has no prior cache and discovers/reconstructs it through signed ANS plus IPFS-compatible retrieval.
- A goes offline; C can reconstruct from independently retained providers.
- A separate OS process restarts B with the same durable store and can still serve its retained blocks and recover its indexes.
- Provider records are renewed after restart; tests distinguish provider discovery from guaranteed persistence.
- Missing blocks, corrupt CIDs, altered manifests, invalid signatures, version gaps, forks, stale checkpoints, unauthorized custody and private-block requests are rejected safely.
- Graceful shutdown closes network services before datastore closure; run tests under the race detector.
- Benchmarks measure memory, startup time, idle goroutines, active connections, disk footprint and transfer throughput. Report configurations and test conditions; do not claim “lightweight” without measurements.

## Implementation sequence

1. Audit the existing interfaces and branch/PR work; do not duplicate features already implemented.
2. Define a PER-owned node lifecycle/configuration that composes the existing store, one libp2p host, standard IPFS-compatible routing/exchange and PER ANS.
3. Integrate standard Bitswap/IPFS content exchange against the existing verified block-store contract. Keep the PER-specific protocol only where it provides distinct PER semantics.
4. Implement manifest/DAG closure publication and complete verified recovery.
5. Add independent-process restart, multi-node, malicious-provider and interoperability tests.
6. Benchmark and tune resource limits; only then call the implementation lightweight.
7. Merge only tested capabilities into `main`. Keep Cloudflare deployment out of the target architecture; do not close PR #30 until the IPFS acceptance criteria are met. Keep PR #33 until its own restart and integration gates pass.

## Non-goals

- Rewriting Kubo in PER.
- Making a single gateway, Kubo daemon, Render service or Cloudflare deployment mandatory.
- Treating provider announcements, pins or retention receipts as proof of permanent global availability.
- Replacing PER's organism identity, evolution, custody or authority model with IPFS primitives.
