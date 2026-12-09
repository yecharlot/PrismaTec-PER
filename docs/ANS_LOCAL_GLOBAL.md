# ANS on PER: local and global namespaces

## Purpose

ANS preserves PrismaTec's existing application naming model. A name such as
`sales.app.ans` resolves to a persistent organism (`RootCID`) and an immutable
application content CID. ANS is not conventional DNS, IPNS, or a hosting vendor.

PER owns the signed record format, version checks, local persistence and
resolution semantics. IPFS transports and stores immutable content; it does not
grant name ownership or decide which organism version is legitimate.

## Two independent scopes

- **Local ANS**: records are keyed by an explicit `NetworkID`. Different LANs,
  VPNs, labs or isolated PER deployments can use the same name without seeing
  each other's records. Resolution must supply the intended network ID.
- **Global ANS**: records use a separate global namespace and no NetworkID.
  Global records are never silently used as a fallback for a missing local
  name. This avoids accidental namespace leakage or shadowing.

A local ANS registry works without Internet access or a global IPFS connection.
Its durable records live in the existing PER local IPFSStore datastore; this
does not change the default local backup path or turn that store into IPFS
global.

## Record and authority

Each record contains:

- Scope and (for local records) NetworkID.
- Fully-qualified lowercase name ending in `.ans`, for example
  `sales.app.ans`.
- Stable `RootCID` of the organism.
- Monotonic record Version.
- Immutable CIDv1/raw application ContentCID.
- Optional NodeID/PeerID provider hints.
- Ed25519 owner public key, timestamp and signature.

The owner signs every registration or update. Updates must preserve the
registered owner key and RootCID and increase Version. Equal-version divergent
records and stale updates are rejected. A tombstone is a signed record with an
empty ContentCID. A CID proves content integrity, not ownership, custody or
authorization; PER's custody and transition checks remain authoritative for
organism evolution.

## Runtime API

```go
store, err := per.OpenIPFSStore("./data/per-ipfs")
if err != nil { return err }
defer store.Close()

registry, err := per.NewANSRegistry(store)
if err != nil { return err }

// Local resolution is explicitly bound to one PER network.
record, err := registry.Resolve(ctx, per.ANSScopeLocal, "warehouse-lan", "sales.app.ans")

// Global resolution uses the independent global namespace.
record, err = registry.Resolve(ctx, per.ANSScopeGlobal, "", "sales.app.ans")
```

For network propagation, create one `ANSNetwork` per host. It joins both the
local network-ID-isolated topic and the global topic. If the host already has
an `EntityEventBus`, reuse its router so libp2p has only one GossipSub stream
handler:

```go
events, err := per.NewEntityEventBus(ctx, host, revocationStore, networkID)
if err != nil { return err }
ans, err := per.NewANSNetworkWithRouter(ctx, events.GossipSubRouter(), registry, networkID)
if err != nil { return err }
defer ans.Close()
defer events.Close()
```

Without an existing event bus, `NewANSNetwork(ctx, host, registry, networkID)`
creates a dedicated router. Local ANS uses a network-ID-isolated GossipSub
topic; global ANS uses the global topic. Received records are independently
signature-checked and version-checked before being persisted. GossipSub
notifications are not a durable queue; the registry is the durable source of
truth.

For HTTP application serving, `NewANSHTTPHandler` requires three explicit
dependencies: the registry, a block reader and an `ANSRecordAuthorizer`.
This prevents a valid ANS signature alone from bypassing PER's organism
authority checks. Configure one handler for local scope and another for global
scope; neither silently falls back to the other namespace.

## Relationship to global IPFS and autonomous retention

ANS names a PER organism and identifies the content CID and candidate providers.
It does not itself pin content. The planned PER autonomous retention subsystem
must coordinate independent PER nodes that retain blocks in their own local
IPFS stores, audit availability, repair missing replicas and advertise only
verified providers. This removes the need to contract an external pinning
service; it cannot remove the physical need for at least one online custodian
with durable storage.

The existing local IPFSStore and backup remain separate from IPFS global.
Global discovery/provider records and Bitswap-compatible content transfer are
separate integration work: the current PER peer discovery supports mDNS for
LANs and configured static peers, while its custom block exchange is not
Bitswap. Therefore this first ANS implementation does not claim automatic
discovery of arbitrary public IPFS providers or global content availability.

## Deployment model

- **Standalone/local LAN**: local registry resolves immediately from its local
  datastore. ANSNetwork can replicate signed names among connected nodes using
  the local network topic. mDNS/static peer discovery remains the transport
  configuration.
- **Global PER overlay**: global registry records propagate among connected
  PER peers on the global topic. Nodes need configured reachable peers until
  global bootstrap/DHT integration is completed.
- **Application hosting**: a resolver reads the ANS record, validates its
  signature and version, locates an eligible provider, retrieves the immutable
  content, verifies the CID, and asks PER to validate the organism's legitimate
  version before serving it.

## Explicit non-goals of this increment

This increment does not claim to implement public DNS delegation, IPFS DHT
bootstrap, Bitswap interoperability, automatic NAT traversal, global name
governance/transfer, distributed consensus, or the autonomous retention/repair
engine. Those require separate adapters and integration tests. ANS local
resolution and signed scoped record exchange are the first foundation, not a
claim that the global network is already deployed.
