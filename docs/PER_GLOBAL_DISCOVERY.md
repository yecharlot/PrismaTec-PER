# PER Global Discovery and ANS Resolution

Status: architecture contract for the next implementation phase.
Base: `main` after the ANS local/global and Kubo retention merges.

## Objective

Allow a PER node with no prior relationship to another node to discover a globally published ANS name, obtain signed routing metadata, connect to an advertised PER peer, retrieve the immutable application content, and then independently validate the organism's identity, version, authority, and content.

This is discovery and resolution, not consensus and not a transfer of organism authority.

## Network separation

PER discovery MUST run on its own libp2p Kademlia namespace:

- Protocol prefix: `/prismatec-per/ans`
- Application record namespace: `ans`
- Record key: deterministic, normalized key derived from the fully-qualified lowercase ANS name.
- Bootstrap peers: explicit PER-operated multiaddresses, configurable by node operators.
- DHT mode: automatic reachability mode by default; only publicly reachable nodes should serve DHT queries.
- Routing-table persistence: a durable PER-owned datastore, or explicitly documented ephemeral mode. It must not silently share Kubo's administrative or routing state.

PER MUST NOT join the public Amino DHT using custom ANS validators. The public IPFS DHT requires the standard IPFS record validators and protocol behavior. Kubo remains a separately operated IPFS node for content routing and Bitswap; the PER discovery DHT carries PER name records and peer discovery only.

## ANS record contract

A global DHT value is a transport copy of an existing signed `ANSRecord`, not a new naming authority.

Before accepting a value, a PER node MUST:

1. Decode one bounded record and reject trailing or unknown data.
2. Require `Scope == global` and an empty `NetworkID`.
3. Validate the canonical `.ans` name and record structure.
4. Verify the Ed25519 owner signature using the existing ANS signing payload.
5. Reject expired, malformed, or unsupported schema/version data according to explicit policy.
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
- Rate limits, record size limits, record expiry, replay handling, and provider-address validation are required.
- DHT availability is best-effort. Local ANS resolution and local organism operation must continue when global discovery is offline.

## Acceptance tests before merge

1. Two-node DHT test: node A publishes a signed global ANS record; node B starts with no prior peer knowledge and resolves it through configured bootstrap discovery.
2. Three-node test: a third node can resolve after the original publisher is offline, within the record's validity window.
3. Invalid-signature, wrong-scope, wrong-network, stale-version, same-version-conflict, tombstone, malformed-key, oversized-record, and replay tests.
4. Verify a stale DHT value cannot downgrade a newer local ANS record.
5. Verify local ANS records never enter global DHT storage.
6. Verify a valid ANS record cannot bypass the PER content authorizer.
7. Verify discovery failure leaves local registry and local application operation intact.
8. Run `go test ./...`, `go test -race ./...`, `go vet ./...`, formatting, and static analysis.
9. Run an integration test across independently started processes; an in-memory mock network alone is insufficient for the cold-start claim.

## Implemented foundation (current branch)

- `ANSGlobalDiscovery` defines bounded publish/resolve behavior over an `ANSValueRouter` transport contract.
- Global records are verified with the existing Ed25519 ANS signature and exact scope/name checks before local registration.
- A first-seen, owner-signed global checkpoint may have a version greater than one. This is only a naming checkpoint; it does not validate or authorize the organism's evolution history.
- Existing local checkpoints are preferred over remote values, so stale remote records cannot downgrade a cached version.
- Signed tombstones are cached and prevent an older remote live record from resurrecting a deleted name.
- Unit tests cover cold-start against an isolated in-memory router, signed checkpoint caching, scope rejection, signature tampering, mismatched names, oversized values, and stale tombstone resurrection.

The in-memory router tests validate the transport contract and record semantics only. They do NOT prove Kademlia routing, multi-process cold start, bootstrap discovery, or global availability. A real PER Kademlia adapter and process-level integration tests remain required.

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
