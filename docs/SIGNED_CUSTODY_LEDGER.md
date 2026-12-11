# Signed RootCID custody ledger

PER supports an append-only, authority-signed custody ledger for one RootCID.

## Authority trust

The deployment pins the Ed25519 public key when it constructs
`NewSignedCustodyAuthorizer`. The corresponding libp2p PeerID is derived from
that key; an announcing provider cannot nominate its own authority key.

Each statement binds:

- the exact RootCID;
- a monotonically increasing sequence;
- the previous statement CID;
- the authority PeerID;
- the custodian PeerID;
- grant or revocation;
- the authority-issued timestamp;
- an Ed25519 signature over all preceding fields.

The statement is stored as an immutable CID block. Its event index and the
latest sequence/head checkpoint are committed atomically in the local Pebble
datastore. Appends must extend the exact current head. Replayed, forked,
out-of-order, cross-RootCID, malformed, or incorrectly signed statements fail
closed. Recovery authorization verifies the complete persisted chain before
accepting the latest grant/revocation decision.

## Example

```go
policy, err := per.NewSignedCustodyAuthorizer(store, rootCID, authorityPublicKey)
if err != nil { return err }

head, err := policy.Head(ctx)
if err != nil { return err }

statement, err := per.SignCustodyStatement(
    authorityPrivateKey,
    rootCID,
    head.Version + 1,
    head.HeadCID,
    custodianPeerID,
    per.CustodyGrant,
    time.Now().UTC(),
)
if err != nil { return err }

if _, err := policy.Append(ctx, statement); err != nil { return err }

// Later, revoke the same custodian using the new head/version.
head, err = policy.Head(ctx)
if err != nil { return err }
revocation, err := per.SignCustodyStatement(
    authorityPrivateKey,
    rootCID,
    head.Version + 1,
    head.HeadCID,
    custodianPeerID,
    per.CustodyRevoke,
    time.Now().UTC(),
)
if err != nil { return err }
_, err = policy.Append(ctx, revocation)
```

Use the policy directly with `NewEntitySyncWithCustodyAuthorizer`.

## Operational boundary

The ledger and its high-water checkpoint survive a local Pebble process restart.
A revocation therefore remains effective for that store after restart. The
authority public key must be provisioned through a trusted deployment channel
and protected accordingly.

This implementation does not yet distribute ledger updates, prove that an
offline remote node has received the latest revocation, or prevent rollback of
an entire datastore snapshot restored from an older backup. A remote recovery
node must receive and verify the current ledger before relying on a revocation.
Cross-node revocation propagation, backup rollback witnesses, authority-key
rotation, and delegated sub-authorities remain separate protocol work; none is
implied by a successful local signature check.

## Cross-node synchronization and freshness

The runtime provides a separate libp2p synchronization protocol:

- The authority endpoint is registered with
  `RegisterCustodyLedgerSync(authorityHost, authorityPolicy, authorityPrivateKey, allowedReaderPeerIDs...)`. The endpoint rejects peers not explicitly provisioned as readers.
  The host PeerID and private key must match the public key pinned by consumers.
- A consumer calls `SyncCustodyLedger(ctx, consumerHost, authorityAddrInfo, localPolicy)`.
  The request carries its RootCID, current sequence/head and a fresh random nonce.
- The authority returns only a contiguous suffix and signs the RootCID, current
  sequence/head and nonce. The consumer verifies the authenticated remote
  PeerID, pinned authority signature, nonce, chain links and final checkpoint.
  Each event is appended through the same local verification and atomic
  persistence path as an authority-created event.
- A stale local head, wrong authority, altered response, nonce mismatch,
  truncated suffix, invalid event, unavailable authority or cancelled request
  cannot be treated as a successful synchronization.

For network recovery that requires current revocation state, use
`NewFreshSignedCustodyAuthorizer` as the `CustodyAuthorizer` supplied to
`NewEntitySyncWithCustodyAuthorizer`. It performs an authority synchronization
before each remote custody decision and fails closed if the authority cannot
be reached. Passing `SignedCustodyAuthorizer` directly checks the locally
verified ledger only; that mode is suitable for explicitly offline/local
policy, not for proving that a remote custodian has not since been revoked.

The protocol is authority-pull, not consensus. It does not elect authorities,
merge forks, or make an authority available during a partition. A signed nonce
response proves the authority's head at the time of that challenge; it cannot
prevent a revocation issued immediately after the response. Deployments must
keep the freshness challenge adjacent to the protected recovery operation and
treat authority unavailability as denial for remote recovery.

This synchronization phase still does not provide an independent rollback
witness. Restoring the authority's entire datastore from an old snapshot can
restore an old signed head. Detecting that failure requires a separately
operated monotonic witness outside the datastore's backup/failure domain.
