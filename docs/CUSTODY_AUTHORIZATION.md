# Custody authorization

## Identity is not authority

Entity synchronization verifies the libp2p identity signature on each provider manifest and checks that the signer PeerID is the connected provider. This authenticates control of a transport identity. It does not grant that peer authority over a RootCID.

PER therefore exposes a separate `CustodyAuthorizer` policy:

```go
policy, err := per.NewPeerIDAllowlist(trustedCustodianPeerID)
if err != nil { return err }

syncer, err := per.NewEntitySyncWithCustodyAuthorizer(store, host, dht, policy)
if err != nil { return err }

manifest, err := syncer.SyncEntity(ctx, rootCID)
```

The policy is evaluated only after manifest signature and structural validation, and before the provider is accepted as a recovery candidate. An unauthorized provider is rejected with `ErrCustodyUnauthorized`; it is not allowed to supply the entity DAG through that candidate.

## Root-scoped policy

For deployments that host multiple organisms, prefer `RootScopedCustodyAllowlist`. It binds each transport identity to explicit RootCID membership, so permission for one organism does not imply permission for another:

```go
policy, err := per.NewRootScopedCustodyAllowlist(map[per.RootCID][]peer.ID{
    rootA: {custodianA},
    rootB: {custodianB, custodianC},
})
if err != nil { return err }

syncer, err := per.NewEntitySyncWithCustodyAuthorizer(store, host, dht, policy)
```

The constructor defensively copies the supplied map and peer slices. Missing RootCID entries and cross-entity peer reuse are denied. Create a new policy instance when membership changes; the policy is immutable after construction.

## Built-in policy

`PeerIDAllowlist` is an immutable allowlist keyed by libp2p PeerID. Construct a new policy when membership changes. It rejects empty configurations, empty identities, canceled contexts, and peers not explicitly listed.

Applications can implement `CustodyAuthorizer` or use `CustodyAuthorizerFunc` to integrate a governance registry, signed delegation chain, organizational policy, or other authority source without coupling the runtime to a particular identity provider.

## Compatibility and security boundary

`NewEntitySync` remains available for transport setup and publishing (`ProvideEntity`). It does not configure custody authorization, so `SyncEntity` fails closed with `ErrCustodyUnauthorized` until an explicit policy is supplied. Use `NewEntitySyncWithCustodyAuthorizer` for every recovery/synchronization path. A valid provider signature alone is never sufficient to authorize custody.

The allowlist is a local trust policy, not distributed consensus. It does not provide quorum custody, delegation, expiry, revocation propagation, key rotation, or fork resolution. Those require explicit governance and protocol semantics and must not be inferred from a PeerID signature.

Block exchange remains public in this phase. Do not publish confidential entity records until block-level authorization and encryption are implemented.
