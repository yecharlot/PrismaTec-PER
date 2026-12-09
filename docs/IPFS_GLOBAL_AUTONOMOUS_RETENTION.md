# IPFS Global and Autonomous Retention (PARR)

## Two deliberately separate persistence domains

PER keeps its existing local persistence unchanged:

- The local `IPFSStore` remains the default durable backup/recovery path.
- A separate node-owned Kubo repository joins the public IPFS network.
- The Kubo repository is not a commercial pinning service. It is operated by
  the PER node itself and stores its own blocks and pins.
- Publishing or retaining a global block does not implicitly copy it into or
  mutate the local PER backup store.

This gives a PER node two independently managed copies/domains, with separate
failure modes and configuration.

## Kubo adapter

`KuboIPFSClient` uses the Kubo HTTP RPC API:

- `block/put` with CIDv1/raw/SHA-256 and `pin=true` to publish and pin locally.
- `block/get` to retrieve a block through the node's IPFS exchange.
- `pin/add` to re-establish a local direct pin.
- `pin/ls` plus a CID-verified read to verify local retention.

The adapter recomputes the CID on both upload and download and rejects mismatched
bytes. It accepts plain HTTP only for loopback endpoints. Remote RPC requires
HTTPS and a bearer token. **Never expose Kubo's administrative RPC API to the
public Internet**; keep it bound to loopback or behind a private authenticated
tunnel/proxy.

Example:

```go
kubo, err := per.NewKuboIPFSClient(per.KuboConfig{
    APIURL: "http://127.0.0.1:5001",
})
if err != nil { return err }

local, err := per.OpenIPFSStore("./data/per-local-backup")
if err != nil { return err }
defer local.Close()

retention, err := per.NewAutonomousRetention(local, kubo)
if err != nil { return err }

// Publish an existing local PER block to this node's own global IPFS node.
if err := retention.PublishLocalBlock(ctx, contentCID); err != nil {
    return err
}
```

For a remote Kubo endpoint, use HTTPS and a bearer token stored in the node's
secret manager, never in source code or chat.

## PARR: PER Autonomous Replication and Retention

The first retention engine operations are:

1. `PublishLocalBlock`: read and verify the local PER block, import it into
   this node's Kubo repository, pin it and verify the local pin.
2. `RetainGlobalBlock`: retrieve a CID through IPFS global, verify bytes,
   pin them in this node's Kubo repository and verify the local pin.
3. `RetainAndAttest`: perform retention and issue a signed Ed25519 receipt.
4. `ValidateRetentionSet`: count only valid signed receipts that are also
   authorized by a PER-provided `RetentionReceiptAuthorizer`.

A receipt proves that a node verified a local pin at a specific time. It does
not prove future uptime. A policy requiring three distinct NodeIDs and PeerIDs
must also validate the mapping between those identifiers and the receipt key;
that is why a PER identity/custody authorizer is mandatory.

Each participating PER node can run its own Kubo daemon and retain the same
content independently. This removes the need to contract an external pinning
provider. It does not remove the physical need for independent storage,
electricity, network access and periodic verification.

## Bitswap size and content packaging

The current PER local block format is CIDv1/raw/SHA-256. The Kubo adapter
enforces the standard 2 MiB Bitswap block ceiling. Larger files must be split
into a DAG/CAR-compatible package before global publication; the adapter does
not silently create a different CID or pretend an oversized raw block is
globally transferable.

## Current boundaries

- The existing local IPFSStore and default backup remain unchanged.
- This adapter talks to a node-owned Kubo daemon; it is not a managed pinning
  service and is not yet an embedded Kubo runtime.
- The current implementation publishes individual raw blocks. Complete
  entity/application DAG export, chunked UnixFS/CAR publication and recursive
  retention are follow-up integration work.
- The first ANS global GossipSub namespace propagates among connected PER peers.
  Public discovery/bootstrap for arbitrary PER nodes and globally resolving
  ANS names from a cold start are not yet implemented.
- Retention receipts are signed and threshold-checked, but durable receipt
  exchange, periodic audits, replica repair orchestration and policy-driven
  minimum replica enforcement across the whole network remain follow-up work.
- No global consensus, leader election or automatic fork resolution is claimed.

The target architecture is a network of independent PER nodes. Each node
operates its own IPFS-global participant and pin store; PER governs identity,
ANS ownership, version legitimacy, privacy and retention policy.
