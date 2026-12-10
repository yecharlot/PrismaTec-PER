# PER Global Discovery and ANS Resolution

Status: adapter implemented; two-host Kademlia value-routing test and CI (format, module graph, vet, unit tests, race detector) pass. Three-node publisher-offline test passes in CI. It uses a deterministic A-B-C connection chain, verifies that B received the value before A shuts down, and then resolves from C.
Base: `main` after the ANS local/global and Kubo retention merges.

## Objective

Allow a PER node with no prior relationship to another node to discover a globally published ANS name, obtain signed routing metadata, connect to an advertised PER peer, retrieve the immutable application content, and then independently validate the organism's identity, version, authority, and content.

This is discovery and resolution, not consensus and not a transfer of organism authority.

## Network separation

PER discovery MUST run on its own libp2p Kademlia namespace:

- Protocol prefix: `/prismatec-per` (Kademlia protocol isolation).
- Application record namespace: `ans` (value keys use `/ans/<fully-qualified-name>`).
- Record key: deterministic, normalized key derived from the fully-qualified lowercase ANS name.
- Bootstrap peers: explicit PER-operated multiaddresses, configurable by node operators.
- DHT mode: automatic reachability mode by default; only publicly reachable nodes should serve DHT queries.
- DHT datastore: explicit `datastore.Batching` supplied by the operator and owned by PER; it must not silently use an in-memory default or Kubo's internal datastore.

PER MUST NOT join the public Amino DHT using custom ANS validators. The public IPFS DHT requires the standard IPFS record validators and protocol behavior. Kubo remains a separately operated IPFS node for content routing and Bitswap; the PER discovery DHT carries PER name records and peer discovery only.

## ANS record contract

A global DHT value is a transport copy of an existing signed `ANSRecord`, not a new naming authority.

Before accepting a value, a PER node MUST:

1. Decode one bounded record and reject trailing or unknown data.
2. Require `Scope == global` and an empty `NetworkID`.
3. Validate the canonical `.ans` name and record structure.
4. Verify the Ed25519 owner signature using the existing ANS signing payload.
5. Reject malformed, oversized, or unsupported schema/version data according to explicit policy.
6. Compare owner key, RootCID, and monotonically increasing version against the local registry.
7. Persist through `ANSRegistry.Register`; never overwrite local state with a stale or divergent record.

Local-scope ANS names MUST NOT be published to the global DHT. There is no implicit local-to-global fallback.

A DHT value is untrusted input. DHT placement, provider count, and replication are not proof of ownership, custody, or authorization. The existing PER identity and custody authorizers remain mandatory for serving application content.

## Resolution flow

1. Normalize and validate the requested global ANS name.
2. Query the PER DHT for the corresponding `ans` record.
3. Verify the signed record and register it locally using the current ANS registry rules.
4. Resolve its content CID through the Kubo/IPFS content-routing path.
5. Discover candidate provider peers and connect through libp2p.
6. Retrieve the immutable content block or DAG.
7. Validate CID integrity, then validate the organism manifest, RootCID, version chain, evidence, and custody authorization through PER.
8. Only after all checks succeed may the application-serving layer expose the content.

Failure at any validation step must fail closed. A successful DHT lookup alone MUST NOT make an application servable.

## Operational requirements

- No public Kubo RPC endpoint. Kubo RPC remains loopback-only or HTTPS with an explicit bearer token.
- Bootstrap addresses are configuration, not hard-coded trust anchors.
- A node behind NAT may operate as a DHT client; relay/AutoNAT support is a separate transport capability and must not be claimed until tested.
- DHT records are signed but not confidential. Private application metadata, private CIDs, capability tokens, and encryption keys MUST NOT be published.
- ANS values are configured with no DHT age expiry; signed monotonic versions and tombstones govern name evolution. Operators must manage datastore capacity, backups, and re-publication/replication. This does not guarantee global permanence.\n- Rate limits, record size limits, replay handling, and provider-address validation are required.
- DHT availability is best-effort. Local ANS resolution and local organism operation must continue when global discovery is offline.

## Acceptance tests before merge

1. Two-host Kademlia test: two independent libp2p hosts, DHT instances, and datastores are connected; A publishes a signed global ANS record and B resolves it through the real Kademlia ValueStore. This currently validates transport across hosts, but not bootstrap-only discovery or separate OS processes.
2. Three-node test: node A publishes, node B verifies it received the replicated value, A goes offline, and node C resolves through the remaining DHT. Added as `TestANSKademliaThreeNodeResolveAfterPublisherOffline`; passed `go test ./...`, `go test -race ./...`, `go vet ./...`, formatting, and module verification on commit `6c36b6554d96041b3902317ef351220f9b2cb236`.
3. Invalid-signature, wrong-scope, wrong-network, stale-version, same-version-conflict, tombstone, malformed-key, oversized-record, and replay tests.
4. Verify a stale DHT value cannot downgrade a newer local ANS record.
5. Verify local ANS records never enter global DHT storage.
6. Verify a valid ANS record cannot bypass the PER content authorizer.
7. Verify discovery failure leaves local registry and local application operation intact.
8. Run `go test ./...`, `go test -race ./...`, `go vet ./...`, formatting, and static analysis.
9. Run an integration test across independently started processes; an in-memory mock network alone is insufficient for the cold-start claim.

## Implemented foundation (current branch)

- `TestANSKademliaTwoNodeColdStartResolution` passes with separate libp2p hosts, DHT instances, and datastore instances. The test explicitly connects the hosts; it is not yet a bootstrap-only or independent-process test.
- Latest commit `2b72735fdbe00751e58bc895b2e6d3c4fc60c5d4` passes both GitHub Actions workflows, including `go vet`, `go test ./...`, and `go test -race ./...`.

- `ANSGlobalDiscovery` defines bounded publish/resolve behavior over an `ANSValueRouter` transport contract.
- Global records are verified with the existing Ed25519 ANS signature and exact scope/name checks before local registration.
- A first-seen, owner-signed global checkpoint may have a version greater than one. This is only a naming checkpoint; it does not validate or authorize the organism's evolution history.
- Existing local checkpoints are preferred over remote values, so stale remote records cannot downgrade a cached version.
- Signed tombstones are cached and prevent an older remote live record from resurrecting a deleted name.
- Unit tests cover cold-start against an isolated in-memory router, signed checkpoint caching, scope rejection, signature tampering, mismatched names, oversized values, and stale tombstone resurrection.

`runtime/ans_kademlia.go` now implements `ANSValueRouter` using `go-libp2p-kad-dht v0.41.0`, a PER-only protocol prefix, the `ans` validator, operator-supplied bootstrap peers, automatic reachability mode, and an explicitly supplied datastore. DHT value age expiry is disabled so the DHT does not discard a signed record solely because of age; this is not a global durability or replication guarantee.\n\n`runtime/ans_kademlia_test.go` covers validator scope/signature/name checks and highest-version selection with fork rejection. The in-memory router tests still validate only the transport contract and record semantics. They do NOT prove Kademlia routing, multi-process cold start, bootstrap discovery, publisher-offline replication, or global availability. Three-node publisher-offline resolution is now covered by a passing Kademlia integration test. Bootstrap-only cold-start resolution is now covered by `TestANSKademliaTwoNodeColdStartResolution`; independent OS-process cold-start and persistent DHT datastore restart/recovery remain required.

## Implementation sequence

1. Pin a Kademlia DHT release compatible with the repository's current libp2p dependency before adding imports. Avoid an unreviewed libp2p major/minor stack upgrade.
2. Implement a PER-owned DHT adapter and ANS record validator.
3. Add explicit bootstrap/configuration and lifecycle management.
4. Integrate global ANS resolution without changing local registry semantics.
5. Integrate Kubo content retrieval and the real PER content authorizer.
6. Validate cold-start and multi-process behavior before merging.

## Non-goals

- No replacement of ANS with DNS or IPNS.
- No use of Amino's public DHT for PER custom records.
- No global consensus, leader election, or authority delegation.
- No automatic promotion of local records.
- No claim of global availability based only on GossipSub.
- No automatic publication of private content or metadata.
