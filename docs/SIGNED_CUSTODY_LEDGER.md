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
