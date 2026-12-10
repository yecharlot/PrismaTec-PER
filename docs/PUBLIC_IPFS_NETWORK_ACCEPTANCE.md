# Public IPFS Network Acceptance — PER

Status: **not yet accepted**. This document defines the evidence required before PR #34 can be considered merge-ready. A passing local integration test or green CI is not evidence of sustained public-network durability.

## Current automated-test baseline (verified from source)

The existing integration tests establish an important but narrower baseline:

- `TestPublicIPFSDiscoveryToNativeBitswapFetch` runs two libp2p hosts bound to `127.0.0.1`, uses in-memory MapDatastore instances for both DHT routers, and verifies provider lookup followed by a native Bitswap fetch.
- `TestPublicIPFSKademliaProviderDiscoveryAcrossHosts` also runs two loopback hosts and in-memory DHT datastores. It negotiates the standard Amino protocol and verifies provider discovery between those local DHT instances.
- `TestPublicIPFSIndependentProcessDiscoveryAndBitswap` proves provider-record survival across a DHT-router restart using independent OS processes and persistent Pebble DHT datastores. `TestPublicIPFSProviderProcessRestartPreservesIdentityAndProviderRecord` goes further: it destroys and recreates the provider OS process, host, DHT router, and Bitswap engine with the same persisted Ed25519 identity and DHT datastore; the restarted provider does not call `Provide` again, and a consumer with a cleared DHT cache discovers and fetches the block. These are strong persistence/restart tests, but their addresses are still loopback and their DHT topology is a controlled two-node test—not the public IPFS network.
- The Kubo and Helia workflows prove interoperability against their pinned test peers in CI; they are not sustained public Amino DHT availability tests.

Therefore, the current automated evidence proves local protocol behavior and selected interoperability, not public-network participation, multi-network reachability, or durable provider-record republishing. The public-network acceptance scenarios below remain outstanding. This distinction is intentional and must remain visible in release claims.

## Scope and invariants

The test exercises the native PER Amino DHT provider routing, native Bitswap engine, IPFSStore, and complete EntitySync recovery. Kubo is an optional interoperability participant, not a runtime prerequisite. The test must not introduce a gateway, commercial pinning service, or mandatory external daemon.

The following invariants are non-negotiable:

- RootCID remains the stable conceptual identity; version and CommitCID advance independently.
- Every fetched block is CID-verified before it can be persisted or activated.
- A provider's transport identity is not custody authority. Recovery uses an explicit CustodyAuthorizer policy.
- Public routing never announces or serves private blocks, including through HAVE/DONT_HAVE.
- Failed or incomplete DAG recovery leaves the prior local head and durable indexes unchanged.
- Discovery, provider reachability, block availability, and custody authorization are measured separately.

## Test topology

Use at least three independently operated PER nodes on separate hosts and networks. Record the software versions, PeerIDs, public multiaddresses, bootstrap configuration, network/region, and clock source for each run. Do not use multiple processes on one machine as a substitute for independent network paths.

1. **Publisher/custodian A** creates and commits a test entity and publishes the complete public DAG.
2. **Custodian B** independently discovers A and retrieves the full DAG.
3. **Recovery node C** starts with an empty store and no cached provider records, discovers an eligible custodian, and reconstructs the entity.
4. At least one run must use a second eligible provider so the test can distinguish provider discovery from actual block availability.

Use synthetic, non-sensitive payloads only. Do not publish private content or production entity data.

## Acceptance scenarios

### A. Public DHT participation

- Join the configured public IPFS Amino DHT using the documented bootstrap policy.
- Verify provider records are published and discoverable from an independent network.
- Repeat lookup after clearing the consumer's local routing cache.
- Record lookup latency, discovered provider count, reachable provider count, and successful Bitswap fetch count separately.
- Verify the node remains useful after reconnect/restart without manually re-announcing records when the DHT's persistence/republishing contract says the record should remain available.

### B. Sustained availability and churn

- Keep the test DAG available for a minimum 24-hour observation window; repeat over a longer 7-day window before declaring operational durability.
- During the window, restart one custodian, remove another provider after discovery, and make a third provider unavailable.
- Verify recovery from a different authorized provider where one exists.
- Record intervals where no provider is reachable. Do not interpret a successful earlier fetch as proof of continuous availability.
- Measure provider record expiry/republishing behavior rather than assuming it.

### C. Adversarial providers

Exercise distinct failure classes, not only CID mismatch:

- Correct CID prefix but incorrect payload digest.
- Malformed or truncated Bitswap messages and invalid protobuf fields.
- Provider advertises a block but does not serve it, times out, or resets the stream.
- Provider returns a valid block for a different requested CID.
- Provider advertises a stale or conflicting entity manifest.
- Provider has a valid PeerID signature but is not authorized by the custody policy.
- Provider attempts to expose a private CID or private block through public routing/protocol paths.

For every case, assert bounded resource use, deterministic error classification, no unauthorized activation, no private-data disclosure, and no corruption of the previously committed local head.

### D. Complete entity DAG recovery

- Create an entity with multiple versions, causal evidence, outbox envelopes, and cognitive dependencies where enabled.
- Recover from a fresh independent node using DHT discovery and native Bitswap, without the PER-specific block-exchange fallback.
- Validate every block CID, commit-chain link, RootCID, version sequence, evidence hash, outbox index, and cognitive dependency.
- Interrupt transfer at several points, restart the consumer, and verify it either resumes safely or retries from a clean state.
- Assert that an incomplete DAG never installs a new head and never leaves partially indexed remote state.

### E. Retention and backup recovery

- Distinguish a local retention marker/pin from an independently reachable replica. A receipt proves only the point-in-time check it actually records.
- Destroy one custodian's process and local store; verify the entity can still be recovered from another independent authorized replica.
- Export a backup, restore into a fresh store, and compare RootCID heads, commit chains, block CIDs, pins, and outbox state.
- Repeat restore validation after an interrupted/invalid archive and assert the destination remains unchanged.

## Metrics and evidence

For each scenario preserve machine-readable results containing:

- test ID, UTC start/end, software versions, network topology, and node PeerIDs;
- DHT lookup latency and result counts;
- provider reachability and Bitswap success/failure by provider;
- block and DAG byte counts, transfer throughput, and recovery duration;
- churn/restart events and time to successful failover;
- adversarial case, expected rejection, observed rejection, and resource bounds;
- pre/post RootCID head, version, CommitCID, and store integrity checks.

Do not publish private keys, capability tokens, private payloads, or unredacted operational secrets in artifacts.

## Opt-in cross-network smoke probe

The repository now includes `runtime/public_ipfs_internet_smoke_test.go` and the manually triggered GitHub Actions workflow `.github/workflows/public-ipfs-network-smoke.yml`.

- The workflow accepts a provider multiaddress ending in `/p2p/<PeerID>`, a synthetic public CIDv1/raw block CID, and optional semicolon-separated Circuit Relay v2 multiaddresses.
- The GitHub-hosted runner joins the standard public Amino DHT using the library's default public bootstrap peers, verifies that the expected provider record is discovered, then retrieves the block through PER's native Bitswap 1.2.0 engine.
- `BuildPublicNetworkHostOptions` exposes opt-in AutoNAT v2, hole punching, UPnP/NAT-PMP port mapping, and operator-supplied Circuit Relay v2 peers for use when constructing the caller-owned PER libp2p host. The helper does not replace host identity, transports, listen addresses, or lifecycle.
- The smoke consumer enables AutoNAT v2, hole punching, and port mapping. Optional relay multiaddresses can be supplied to the workflow; AutoRelay then attempts relay reservations and can advertise relay routes for NAT-restricted peers. These mechanisms are assistance, not guarantees: hole punching requires cooperating peers and relay topology, and symmetric NAT or restrictive firewalls may still prevent direct connectivity.
- Provider addresses must be globally routable; loopback and private-only addresses are rejected. The test does not silently fall back to a local peer or a gateway.
- The workflow preserves the test log as a 30-day artifact. Run it repeatedly from a separate network and retain the run URL/artifact with the acceptance evidence.

### Recorded independent public-network smoke result — 2026-12-10

**Status: passed repeatedly, including the latest Bitswap code**

- GitHub Actions PR #34 run: https://github.com/yecharlot/PrismaTec-PER/actions/runs/48484610858
- Preserved evidence artifact: https://github.com/yecharlot/PrismaTec-PER/actions/runs/48484610858/artifacts/16371619072
- Provider PeerID: `12D3KooWG8Ugvjo7zxZuDRTbjjBSkTNpnvx3FpYeU4Y3471CADVu`
- Provider address: `/dns4/per-public-ipfs-provider-0w04.onrender.com/tcp/443/wss/p2p/12D3KooWG8Ugvjo7zxZuDRTbjjBSkTNpnvx3FpYeU4Y3471CADVu`
- Synthetic CID: `bafkreigrmgfnifawtwer477phiqvfukf5lyf6z56aff6wvvkbhskmxmfsu`
- The GitHub-hosted runner (westus3) used a fresh consumer process and empty in-memory DHT datastore, joined public Amino DHT, discovered the Render provider, fetched the block using PER native Bitswap 1.2.0, and verified the returned bytes against the requested CID.
- Result: `PUBLIC_IPFS_SMOKE_RESULT ... bytes=82 elapsed=605ms network_path=public_amino_dht+native_bitswap`.
- The same independent smoke job was rerun after the Render service redeployed at 2026-12-10 06:08:40 UTC. Run attempt 2 also passed: `bytes=82 elapsed=130ms`; artifact: https://github.com/yecharlot/PrismaTec-PER/actions/runs/48484610858/artifacts/16372465715. The provider PeerID and public multiaddress remained unchanged across the redeploy.
- A fresh delegated-routing query after that redeploy continued to return the same provider record for the CID.
- After the subsequent provider build `88775063ea88de4d6e7c2315a9217cec06fa408f` went Live, the independent smoke job was run again (run attempt 3) and passed: `bytes=82 elapsed=765ms`; artifact: https://github.com/yecharlot/PrismaTec-PER/actions/runs/48484610858/artifacts/16373056152.
- That provider build emitted `PER_PUBLIC_IPFS_PROVIDER_ANNOUNCE_PARTIAL` with 141 validated routing-table peers and a 12-hour reprovide interval. The external smoke result confirms that the partial announcement was discoverable and the block remained retrievable from the independent runner.
- Final smoke against the latest CID-prefix response-correlation code passed in PR run https://github.com/yecharlot/PrismaTec-PER/actions/runs/48486247666: `bytes=82 elapsed=548ms`; artifact: https://github.com/yecharlot/PrismaTec-PER/actions/runs/48486247666/artifacts/16372511844.
- The native Bitswap regression test `TestNativeBitswapRejectsPayloadWithMismatchedCID` now exercises explicit rejection of a payload whose bytes do not match the requested CID. The full Go test, race-detector, and static-analysis job passed three consecutive verification cycles on the updated code; a further full verification passed with the final smoke job.
- An independent delegated-routing query also returned the same PeerID and WSS address for this CID.
- The first smoke attempt failed because the consumer test treated asynchronous DHT Bootstrap as synchronous. Replacing it with `BootstrapAndWait` fixed the test; the passing run used that corrected path.

This establishes one successful public DHT discovery and CID-verified native Bitswap transfer from an independent network. It does **not** establish three independent custodians, continuous availability, 24-hour/7-day retention, relay failover, adversarial resistance, or complete entity-DAG recovery. Render Free remains an ephemeral test provider.

This is a first cross-network smoke gate, not full public-network acceptance. It tests a public-address provider reached from a GitHub-hosted runner. It does not yet prove two NAT-restricted nodes can hole-punch, relay failover, 3 independently operated custodians, 24-hour availability, 7-day availability, or complete entity DAG recovery. Those remain separate merge gates.

## No-VPS public provider: Render Free WebSocket probe

The repository includes an optional test-only provider executable at `cmd/per-public-ipfs-provider` and a Render Blueprint at `render.yaml`.

- The provider uses the standard libp2p WebSocket transport behind Render's public HTTPS/WebSocket ingress and advertises its public `/dns4/.../tcp/443/wss/p2p/<PeerID>` multiaddress.
- It runs PER's native public Amino DHT router and Bitswap 1.2.0 engine. The published payload is synthetic and public; no production entity data is used.
- The provider identity is derived deterministically from a Render-generated secret, so a restart does not silently create a new PeerID.
- The block and local DHT datastore live on the Free service's ephemeral filesystem. The provider recreates the synthetic block and re-announces it at startup and every 12 hours while running.
- Render Free services sleep after 15 minutes without inbound HTTP/WebSocket traffic, can restart at any time, and lose local filesystem changes on restart/sleep. The provider is therefore a temporary smoke-test endpoint, not a durable custodian and not evidence for the 24-hour/7-day availability gate.
- The smoke consumer retries transient Bitswap failures to allow for a Render cold start. A successful result still requires public Amino DHT discovery and CID-verified native Bitswap retrieval.

The Blueprint is configured for the Free plan and has auto-deploy disabled. Creating/planning the Blueprint does not deploy it; the Render plan must be reviewed and explicitly approved before resources are applied. No existing Render service is modified.

## Merge gate

PR #34 remains Draft until all of the following are attached as reproducible evidence:

- [x] Initial public Amino DHT discovery and native Bitswap retrieval from an independent GitHub-hosted network (one successful smoke run; evidence recorded above).
- [ ] 24-hour sustained test and a 7-day follow-up availability observation.
- [ ] Provider churn and failover with independently operated providers.
- [ ] Adversarial test matrix above, including authorization and private-content isolation.
- [ ] Complete DAG recovery from an empty independent node.
- [ ] Retention-loss and backup/restore recovery across independent stores.
- [ ] Performance measurements for DHT lookup, provider churn, block transfer, and full DAG recovery.
- [ ] CI green on the final head SHA and a human-reviewed test report.

A missing provider, unavailable public network, or absence of independent custodians is a recorded limitation—not a reason to weaken the acceptance criteria. No consensus, global availability, or guaranteed future retention claim may be made from these tests.


## CI evidence: multi-version complete Entity DAG recovery — 2026-12-10

The current branch adds `TestEntitySyncRecoversMultiVersionCognitiveDAGThroughNativePublicBitswap` in `runtime/entity_sync_native_bitswap_test.go`.

The test creates a three-version entity and includes:
- a signed transition chain under one stable RootCID;
- an outbox envelope for every committed transition;
- cognitive evidence and its referenced content blocks;
- a versioned AOS definition dependency;
- recovery into an empty IPFSStore through public Amino provider routing and native Bitswap.

Before recovery, the provider's PER-specific block-exchange stream handler is removed. The consumer therefore cannot use that private block-transfer protocol for DAG blocks. The test then verifies the recovered transition history, final state, cognitive history, AOS definition CID, outbox count, and that the entity can be reopened through `RecoverEntity`.

Current tested branch head: `2d9fbd2863dc2058b5846cab3a3fcaf5b5cdcbf6`.

All current-head workflows passed:
- Go verification (format, module graph, vet, provider command tests, full tests, race detector): https://github.com/yecharlot/PrismaTec-PER/actions/runs/48492215923
- Separate unit tests, race detector, and static analysis: https://github.com/yecharlot/PrismaTec-PER/actions/runs/48492216018
- Kubo v0.43.1 bidirectional interoperability: https://github.com/yecharlot/PrismaTec-PER/actions/runs/48492215897
- Helia 7.2.0 bidirectional interoperability: https://github.com/yecharlot/PrismaTec-PER/actions/runs/48492215997
- PER benchmark sample: https://github.com/yecharlot/PrismaTec-PER/actions/runs/48492215865

**Boundary:** this is an automated multi-version DAG recovery test using separate libp2p hosts in one CI environment. It does not prove independent public custodians, provider failover during a live transfer, NAT/relay behavior, 24-hour/7-day retention, or survival after all custodians lose their stores. Those remain open acceptance gates.


## CI evidence: atomic rejection of incomplete Entity DAG — 2026-12-10

The branch also adds `TestInstallEntityDAGFailurePreservesPriorHeadAndIndexes` in `runtime/entity_sync_atomic_install_test.go`.

The test installs version 1 into a fresh destination, then attempts to install version 2 with its latest outbox dependency deliberately omitted. It asserts that the incomplete install is rejected, the original RootCID head and version-1 history remain unchanged, and the new commit block is not partially persisted. It then retries with the complete DAG and verifies successful recovery of version 2.

Current code head tested: `aed28c6b22c9e7d39a52a4e984865cae76bf47ba`.

All five current-head CI workflows passed:
- Go verification including full tests and race detector: https://github.com/yecharlot/PrismaTec-PER/actions/runs/48492756297
- Separate formatting/vet/full tests/race detector: https://github.com/yecharlot/PrismaTec-PER/actions/runs/48492756290
- Kubo v0.43.1 interoperability: https://github.com/yecharlot/PrismaTec-PER/actions/runs/48492756242
- Helia 7.2.0 interoperability: https://github.com/yecharlot/PrismaTec-PER/actions/runs/48492756138
- PER benchmarks: https://github.com/yecharlot/PrismaTec-PER/actions/runs/48492756191

**Boundary:** this validates atomicity at the local persistence boundary and recovery after a clean retry. It does not simulate a process kill at every instruction boundary, a network interruption during a public multi-custodian transfer, or independent backup/retention loss.


## CI evidence: alternate-custodian block failover — 2026-12-10

Added `TestEntitySyncRecoversMissingDependencyFromAlternateAuthorizedCustodian` in `runtime/custodian_block_failover_test.go`.

The test creates three independent libp2p identities and three separate Pebble stores. Custodian B first synchronizes the complete two-version entity from A and then publishes the same signed head. A is deliberately made incomplete by deleting the older transition's outbox block while preserving its current manifest and newer head dependencies. The consumer discovers A first and B second, authorizes both, and must retrieve the missing immutable dependency from B. The recovered entity is checked for the original RootCID, version 2, final state, and both causal transitions.

This demonstrates block-level failover across two authorized custodians when the preferred replica has lost a dependency. It is a local multi-process libp2p integration test with explicit peer discovery, not a public Internet or NAT traversal test.

Current tested code head: `a930d000c699984ca2889ce401c400471403ebcd`.

All five workflows passed:
- Go verification (unit tests, race detector, static analysis): https://github.com/yecharlot/PrismaTec-PER/actions/runs/48527293994
- Go verification (format, module graph, vet, provider command tests, full tests, race detector): https://github.com/yecharlot/PrismaTec-PER/actions/runs/48527293972
- Helia 7.2.0 bidirectional Bitswap: https://github.com/yecharlot/PrismaTec-PER/actions/runs/48527294004
- Kubo v0.43.1 bidirectional Bitswap: https://github.com/yecharlot/PrismaTec-PER/actions/runs/48527294010
- PER benchmarks: https://github.com/yecharlot/PrismaTec-PER/actions/runs/48527294060

**Remaining boundary:** no claim is made yet for three independently operated public custodians, public-DHT manifest discovery across the full failover scenario, NAT/relay failover, long-duration availability, or retention/backup-loss recovery.
