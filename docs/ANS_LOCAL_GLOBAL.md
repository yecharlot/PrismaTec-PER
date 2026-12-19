# ANS on PER: local and global namespaces

## Purpose

ANS maps a stable name such as `sales.app.ans` to a persistent organism
(`RootCID`) and an immutable application content CID. ANS is not conventional
DNS, IPNS, or a hosting vendor.

PER owns signed records, monotonic version rules, local persistence and
resolution semantics. IPFS-compatible content storage transports immutable
blocks; it does not grant name ownership, custody or authority to evolve an
organism.

## Independent scopes

- **Local ANS**: records are keyed by an explicit `NetworkID`. Resolution
  always supplies that network ID.
- **Global ANS**: records use a separate namespace and an empty `NetworkID`.
  Local and global names never silently fall through into one another.

Both scopes persist verified records in the node's ANS registry. Global
publication and cold resolution additionally use `ANSGlobalDiscovery` over a
PER-specific Kademlia DHT. The global DHT uses protocol prefix
`/prismatec-per` and a dedicated Pebble datastore at `ans-dht`; it is not the
public Amino/IPFS DHT.

## Signed record and authority

Each record contains scope, name, RootCID, monotonic version, immutable
ContentCID, optional provider hints, Ed25519 owner public key, timestamp and
signature. The owner signs every registration/update. Updates must preserve
the owner key and RootCID and advance the version. Same-version forks and stale
updates are rejected. Tombstones are signed records with no ContentCID.

A valid signature proves control of the record's signing key; it does not by
itself prove that the key is authorized for the RootCID, that the organism's
latest transition is legitimate, that a node is an authorized custodian, or
that content is currently available. Serving must independently verify PER
organism authority and content integrity.

## Local registry API

```go
store, err := per.OpenIPFSStore("./data/blocks")
if err != nil { return err }
defer store.Close()

registry, err := per.NewANSRegistry(store)
if err != nil { return err }

record, err := registry.Resolve(ctx, per.ANSScopeLocal,
    "warehouse-lan", "sales.app.ans")
```

Local registration/resolution is exposed through authenticated node admin
HTTP and MCP tools `per.ans.register` and `per.ans.resolve`.

## Global Kademlia API and configuration

The node enables global ANS only when `PER_ANS_BOOTSTRAP_PEERS` contains one
or more reachable full libp2p multiaddresses of PER nodes running this same
ANS protocol. Example format:

```bash
PER_ANS_BOOTSTRAP_PEERS="/ip4/203.0.113.10/tcp/4001/p2p/12D3KooW...;/ip4/203.0.113.11/tcp/4001/p2p/12D3KooX..."
```

The example addresses are placeholders, not live peers. Use the actual public
multiaddresses and PeerIDs of trusted PER nodes. Do not put generic public
IPFS/Amino bootstrap peers here: they do not speak the PER ANS protocol.

The node opens its own Pebble datastore under `ans-dht`, starts a Kademlia
router with protocol prefix `/prismatec-per`, and initializes
`ANSGlobalDiscovery`. Without configured bootstrap peers, global operations
return service unavailable while local ANS remains usable.

Authenticated interfaces:

- `POST /api/v1/ans/global/publish`
- `GET /api/v1/ans/global/{name}`
- MCP `per.ans.global.publish`
- MCP `per.ans.global.resolve`

Publishing requires a complete owner-signed global ANS record. The node never
receives the owner's private key. Global resolution verifies the signed record
and caches a durable checkpoint locally. Kademlia transports and selects
records; it is not distributed consensus, DNS delegation, or a guarantee of
long-term retention. The current integration has process-restart and
independent-process recovery tests, but a production deployment still needs
at least two externally reachable PER nodes configured as bootstrap peers and
an operational test across those VPS instances.

## RootCID owner binding and transfer

The runtime now provides a history-backed `RootANSRecordAuthorizer` (`NewANSRecordAuthorizer`). It does not trust the ANS record signature alone: it loads the complete PER record history for the RootCID, verifies each record and the sequential evidence hash chain, then checks the Ed25519 owner key committed in organism state.

The first owner key is committed through `BindANSOwnerKeyOperation` with capability `ans:owner:bind`. A later owner change requires `TransferANSOwnerKeyOperation` and a signature from the previous owner over the domain-separated payload produced by `ANSOwnerTransferSigningBytes`. The signed payload binds RootCID, expected version, transition ID and replacement public key. Ordinary transitions cannot alter or delete the reserved owner-key state.

An ANS record is rejected if its key is not the current owner, if its version predates the transition that established that owner's authority, or if the PER evidence history is detached, incomplete or invalid. Nodes must have the complete verifiable record history available; otherwise authorization fails closed. These rules establish owner authority, but do not by themselves prove custody or content availability.

## Application serving status

The runtime contains `NewANSHTTPHandler`, which can serve an application
bundle by name after resolving its ANS record, authorizing the RootCID through
an explicit `ANSRecordAuthorizer`, and reading the content block from an
explicit block reader. Its unit tests cover successful serving, assets,
path traversal rejection and authorization denial.

**The handler is not yet wired into the production node's HTTP server.** The
node currently exposes the administrative ANS publish/resolve endpoints, not
public application hosting. A production authorizer must bind the ANS owner
key to the legitimate PER organism state/authority and must fail closed when
the organism's current version or custody cannot be verified. Signature-only
authorization is not acceptable.

Application content is currently represented by an immutable CID pointing to
a JSON file map or a single HTML block. A future hosting increment must also
define how content bundles are created, pinned, retrieved from eligible
providers, verified by CID and served with safe path/MIME/cache handling.

## Storage, providers and retention

ANS identifies content; it does not automatically pin it. A provider hint is
not proof of custody. A node must verify that a block is present and retrievable
before advertising it as a verified provider. Independent retention and repair
require a separate mechanism that audits replicas, detects loss and restores
blocks from authorized custodians. At least one online node with durable
storage remains physically necessary.

## Explicit limitations

Current global ANS does not provide:

- Public DNS delegation or resolution by ordinary browsers.
- Automatic application hosting through the production node HTTP server.
- Automatic discovery of arbitrary public IPFS providers through ANS.
- Distributed consensus, global ownership transfer or conflict governance.
- Autonomous replication, retention or repair guarantees.
- Proof that a signed RootCID record represents the latest legitimate organism
  state without the separate PER authority/custody validation path.

These are separate integration steps, not implied consequences of a successful
Kademlia publish or resolve.
