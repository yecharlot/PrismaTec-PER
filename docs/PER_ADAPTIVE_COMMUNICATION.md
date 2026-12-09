# PER Adaptive Communication

## Purpose

PER must select communication mechanisms from observed network capability and operation requirements. It must not assume that Internet access means IPFS-global participation, and it must not make Bitswap mandatory.

The decision-maker belongs to the PER runtime. Pulse remains an advisory event mechanism; transport adapters do not gain authority over entity identity, evolution, custody, authorization, or activation.

## Network capability model

The runtime maintains an expiring, evidence-backed capability snapshot, not a permanent boolean called "online":

- **Local**: local process, loopback, or explicitly configured local peer connectivity.
- **Private PER network**: authenticated peers reachable in the configured PER network, using its own discovery/routing scope.
- **IPFS global discovery**: the node can successfully participate in the configured public IPFS content/peer-routing path and resolve usable provider records. Merely reaching an Internet host, a bootstrap peer, or the PER ANS DHT is insufficient.
- **IPFS block exchange**: at least one usable provider is reachable for the requested public CID and the negotiated IPFS block-exchange protocol is available.
- **Relay-only / constrained**: peers are reachable only through relays, or direct reachability is restricted.
- **Offline / degraded**: discovery, dialing, or transfer is unavailable or failing.

Each capability records observation time, source, network scope, peer identity where applicable, latency/failure history, and expiry. Re-check on connection/disconnection, routing errors, provider lookup outcomes, and bounded periodic refresh. Do not infer global availability from a stale cache.

## Adaptive decision

For each operation, PER evaluates:

1. **Authority and privacy**: Is the requested content public, private, or restricted? Is the caller authorized? Private content must never be announced or served through public IPFS routing/Bitswap.
2. **Scope**: Is the target a local peer, a configured PER network peer, or a public IPFS provider?
3. **Availability**: Is a usable provider/peer currently reachable, not merely listed in a routing response?
4. **Cost and reliability**: Compare expected latency, transfer size, retries, relay use, resource budget, and recent success rate.
5. **Protocol fit**: Choose the protocol that can transfer the requested immutable blocks and is interoperable with the peer.

Preferred behavior:

- Local or same-network transfer: use the most direct authenticated path available; retain the existing PER PeerBlockExchange where appropriate.
- Public IPFS CID with reachable compatible providers: use the IPFS-compatible block exchange (Bitswap when it is supported and advantageous).
- Public IPFS discovery available but no usable Bitswap provider: try another configured IPFS-compatible retrieval path if available; otherwise fall back to PER peers or report temporary unavailability.
- No public IPFS capability: continue operating on local/private PER paths. Do not block entity evolution merely because global IPFS is unavailable.
- Relay-only links: permit bounded relay transfer when policy allows; prefer a direct path if libp2p establishes one.
- Small control signals and reconciliation hints: keep them on Pulse/PER control paths. Do not move control-plane semantics into Bitswap.

The choice is per transfer and may change during a session. A failed or slow transport must not change entity identity, RootCID semantics, authorization, or committed history.

## Separation of responsibilities

- **Pulse**: bounded, advisory wake-up/reconciliation signals; unchanged event shape and semantics.
- **PER authority**: validates signed manifests, RootCID/version chain, ownership, custody, capabilities, privacy, and activation.
- **ANS**: resolves PER entity names/checkpoints in its own scope. The PER ANS namespace is not a substitute for public IPFS content routing.
- **IPFS content routing**: discovers providers for public CIDs.
- **Bitswap**: exchanges immutable blocks with compatible peers; it does not establish trust, prove custody, or authorize entity activation.
- **PeerBlockExchange**: remains a PER-native fallback/transport for configured PER peers.
- **IPFSStore**: remains the durable local content-addressed store; no second authoritative store is introduced.

## Safety and resource rules

- Never announce, provide, or serve private/restricted blocks on public IPFS paths.
- Validate CID, block bytes, manifest references, and PER authority before accepting content for entity recovery or activation.
- Treat provider records and remote blocks as untrusted input.
- Share the existing libp2p host; do not create a parallel host per adapter.
- Bound provider lookups, concurrent transfers, queues, retries, bytes, timeouts, and relay usage.
- Coalesce duplicate in-flight CID requests; honor context cancellation.
- Close exchange, routing, and worker components deterministically before closing shared host/storage.
- Keep transport fallback explicit and observable; never silently downgrade authorization or privacy policy.

## Observability

Expose a read-only communication status containing current capabilities, selected transport, reason for selection, peer/provider identity, scope, latency, retries, and last successful observation. Avoid logging private CIDs, payloads, credentials, or sensitive entity metadata.

## Acceptance criteria

1. Internet access alone never marks IPFS global as available.
2. A successful public IPFS routing/provider lookup and usable peer connection are required before reporting public block exchange as available.
3. A public CID is fetched over Bitswap only when the adapter is enabled, a compatible provider is reachable, and policy/cost checks select it.
4. Private/restricted blocks are never announced or served publicly, including when a CID overlaps with public content bytes.
5. Loss of global IPFS discovery/transfer automatically returns the runtime to permitted local/private PER paths without corrupting state.
6. A node can recover an entity from a validated signed manifest and complete DAG using more than one transport, with identical authority checks.
7. Pulse regression tests and existing PeerBlockExchange behavior remain unchanged.
8. Tests cover global-network detection, stale capability expiry, provider lookup with unreachable peers, relay-only paths, transport selection, fallback, cancellation, resource bounds, and malicious/corrupt blocks.
9. Benchmarks measure discovery overhead and transfer behavior; no end-to-end performance claim is made without multi-node measurements.

## Non-goals

- Bitswap is not mandatory and is not the only IPFS retrieval strategy.
- Public IPFS availability is not inferred from ordinary Internet connectivity.
- Pulse is not a block transport or durable source of truth.
- PER ANS and public IPFS DHT are not merged into one namespace.
- Transport availability never grants authority to evolve or take custody of an entity.
