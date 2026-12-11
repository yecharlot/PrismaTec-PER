# Independent custody rollback witness

## Status

Protocol contract and implementation gate. This document is not evidence that an
independent witness service exists or is deployed. The current custody ledger
remains protected against local process restart and chain tampering, but a full
restore of an older Pebble snapshot can roll its local high-water mark back.

## Security objective

For each RootCID, detect restoration of an authority ledger to a checkpoint
older than one already acknowledged outside the authority's storage and backup
failure domain. The witness is a monotonic checkpoint service, not a consensus
participant and not a second custody authority.

The checkpoint identity is the tuple:

- schema version;
- RootCID;
- pinned authority PeerID;
- monotonically increasing ledger sequence;
- exact custody statement head CID (empty only at sequence zero).

A checkpoint for one RootCID or authority must never affect another.

## Trust and deployment boundary

The witness must run as an independently operated service with a durable
datastore. Its signing key and high-water database must not be stored in,
backed up with, or restored from the PER authority's Pebble store. A second
Pebble directory on the same host, an in-memory adapter, a test fake, or a
sidecar sharing the same backup lifecycle is not an external witness.

Consumers pin each witness Ed25519 public key, distinct service ID and declared
failure domain through trusted deployment configuration. The live Cloudflare
deployment preflight additionally requires distinct account IDs, API tokens,
service IDs, endpoints and signing keys. Production for this phase
uses at least two independently administered Cloudflare witness instances in
two separately controlled Cloudflare accounts, with distinct signing keys,
service IDs, namespaces and backup/restore procedures. The two accounts
separate administrative credentials and account-level control, but remain on
the same provider and therefore do not protect against a Cloudflare-wide
outage or provider-level failure. Do not add a Render or other-provider witness
to this design. Witnesses must not trust a key supplied by the authority or
by an unverified witness response. The witness authenticates the configured authority PeerID before accepting checkpoint
publication. The witness transport may be HTTPS; it does not need to join the
PER libp2p peer network as long as the pinned key, authenticated authority,
nonce-bound receipts, and independent durability requirements are met.

### Cloudflare-only deployment

The witness implementation uses a dedicated Cloudflare Worker backed by a
Durable Object with SQLite storage and transactional updates. Each witness
must use its own dedicated Durable Object namespace, endpoint, signing key
and authority-verification configuration rather than reusing PER's ordinary
persistence namespace. The monotonic tuple must be committed in a Durable
Object transaction before a receipt is signed.

This is a code-level implementation until deployed and tested. The live
acceptance gate requires two separately controlled Cloudflare accounts,
separate Worker/namespace deployments, independently provisioned secrets and
bootstrap anchors, and successful end-to-end smoke and restore tests. The
Cloudflare account split reduces shared administrative risk; it does not
remove the common Cloudflare provider failure domain.

## Monotonic state machine

For a given (RootCID, authority PeerID), the witness stores one durable
high-water tuple (sequence, head CID).

- No prior checkpoint: accept only the exact initial tuple configured as an
  independently verified bootstrap anchor by the operator. Never initialize
  from an untrusted or restored authority snapshot.
- Incoming sequence greater than stored sequence: accept only when the caller
  is the pinned authority and the request is a valid checkpoint publication.
- Incoming sequence lower than stored sequence: reject as rollback.
- Same sequence and same head CID: return an idempotent signed receipt.
- Same sequence and different head CID: reject as a fork/conflict.
- Storage failure, invalid authority, malformed checkpoint, or unavailable
  witness: fail closed; never return a success-shaped receipt.

The witness must commit its high-water update durably before signing/returning
the receipt. A response lost after commit is safe: retrying the same tuple is
idempotent. A response must never be signed before durable commit.

## Required authority write sequence

Production authorities must use a witness-aware append/commit path. The order
is deliberately witness-first so a revocation is never acknowledged locally
before its external monotonic checkpoint exists:

1. Serialize the append against other writers. Validate the signed next event,
   verify the complete local chain, and compute its exact candidate head without
   committing it locally.
2. Publish that exact RootCID/authority/sequence/head tuple to every configured
   independent witness. Each witness must durably commit its high-water update
   before signing its nonce-bound receipt.
3. Verify every receipt against that witness's pinned service identity, key,
   nonce and exact tuple. The production quorum requires at least two distinct
   service IDs, signing keys, Cloudflare account identities and independently
   managed backup/restore procedures; every member must acknowledge.
4. Only after all receipts verify, atomically commit the event block, event
   index and local head in one datastore batch. Return success only after that
   local commit succeeds.
5. If one witness is unavailable after another has committed, or the local
   batch fails after all witnesses commit, leave the authority operation
   unacknowledged and fail closed. Retry the exact same signed statement:
   witness publication is idempotent, and no different event may reuse that
   sequence. The witnesses being ahead of local state intentionally blocks
   authorization until recovery completes.
6. Every authority and consumer custody decision must compare the local head
   with all witness high-water reads. Any unavailable, behind, ahead or
   divergent witness denies the operation.

A local Append through the legacy `NewSignedCustodyAuthorizer` is not a
witnessed commit. Production authorities must use
`NewWitnessedSignedCustodyAuthorizer` with a `QuorumRollbackWitness`; the
authority sync endpoint must use the same witness-set configuration. Consumers
must use `NewFreshSignedCustodyAuthorizerWithWitness`.
## Signed receipt

The implemented witness receipt binds:

- schema version;
- configured witness service ID;
- RootCID;
- authority PeerID;
- sequence and exact head CID;
- request nonce;
- receipt status (`accepted`, `idempotent`, or `read`).

The Worker signs a deterministic canonical encoding of these fields with
Ed25519. The client verifies the signature against the independently pinned
witness public key, the expected service ID, exact checkpoint tuple, status,
and request nonce. The current protocol deliberately uses nonce-bound online
freshness rather than an issue-time field; time alone would not prove that a
receipt reflects the current durable high-water state. A signed receipt is not
a substitute for durable witness state.

## Recovery behavior

- Restoring an authority snapshot older than the witness high-water mark must
  be rejected before any remote custody decision or publication of the old
  state.
- Restoring a consumer snapshot older than the witness checkpoint must force
  synchronization from the pinned authority and witness verification before
  authorization.
- If the authority has a valid newer chain but its local snapshot is behind,
  it may recover the missing signed suffix from a trusted source, then prove
  the exact resulting head to the witness.
- If the witness is unreachable, stale, reset, or cannot prove its durable
  state, witnessed remote recovery is denied. No cached local grant may bypass
  this rule.
- A witness backup restore must itself be protected by an independent
  monotonic mechanism or an operationally documented non-rollback storage
  guarantee. Otherwise the witness merely moves the rollback vulnerability.

## Required implementation and test gates

1. At least two production witness services with pinned, distinct Ed25519
   signing keys, distinct service IDs, independently administered Cloudflare accounts
   and independently managed backup procedures, durable datastores, bounded messages, deadlines,
   authenticated authority allowlists, and graceful shutdown.
2. Atomic durable high-water updates and signed nonce-bound receipts from every
   witness; consumers reject missing or divergent witness state.
3. Witness-aware authority append/commit semantics; no custody decision can
   use an unacknowledged checkpoint.
4. Exact tuple checks on every witnessed authorization.
5. Unit tests: initial checkpoint, monotonic advance, idempotent retry,
   lower-sequence rollback, same-sequence fork, cross-RootCID isolation,
   wrong authority, wrong witness key, bad signature, nonce replay, malformed
   and oversized messages, storage failure, context cancellation.
6. Integration tests with two independent datastore instances and separate
   processes: append grant, append revocation, restore authority snapshot from
   before revocation, and prove the restored authority cannot authorize.
7. Crash-window tests before local commit, after local commit/before witness
   acknowledgement, after witness commit/before response, and after receipt.
8. Independently restore each witness from an older backup while the other
   retains the current checkpoint; prove that the quorum rejects divergence.
   Document backup/restore and shared-Cloudflare-provider rollback assumptions for both.
9. Race detector, full Go tests, static analysis, protocol fuzzing, and
   machine-readable evidence of witness identity, checkpoint, receipt
   verification, and rejection reason.

A memory fake may be used only to test the client state machine. It must never
be described as production rollback protection. Until the independent daemon,
durable state, witness-aware append path, and restore tests all pass, the
rollback-witness gate remains open and PR #34 remains non-merge-ready.


## Cloudflare-native witness restore acceptance

The production topology for this phase is Cloudflare-only. SQLite-backed Durable Objects support point-in-time recovery to a bookmark within the previous 30 days. The storage API exposes `getCurrentBookmark()` and `onNextSessionRestoreBookmark(bookmark)`; the latter schedules restoration on the next object restart. Cloudflare also provides a Durable Object SQLite export command. These capabilities make a controlled rollback drill possible without adding another infrastructure provider.

The PER deployment must still implement and audit a separately authenticated operator procedure for bookmark capture and restoration; the public checkpoint API must never expose restore controls. Acceptance requires recording both witness bookmarks, advancing both to a new tuple, restoring one witness to its older bookmark, proving quorum authorization fails closed against the still-current witness, then recovering and repeating with the other witness. Preserve machine-readable receipts, account/service identities, bookmarks, timestamps, and restore outcomes. PITR's 30-day window and shared Cloudflare provider failure domain must be included in the operational risk statement.


## Live two-witness quorum acceptance

The Cloudflare deployment workflow includes a final quorum smoke after both
Workers have passed their individual live checks. This final step must:

1. Read the exact RootCID and authority PeerID from each HTTPS endpoint using
   independent fresh random nonces.
2. Verify each response's Ed25519 signature against the public key derived
   from that witness's separately configured private key, and verify the
   pinned service ID, schema version, nonce, status and exact expected
   sequence/head tuple.
3. Reject redirects, non-HTTPS endpoints, oversized responses, unavailable
   endpoints, invalid signatures, replayed/non-matching nonces, and any
   checkpoint disagreement.
4. Require both independently identified witnesses to return the same
   RootCID/authority/sequence/head checkpoint before reporting quorum success.

The CI typecheck and script syntax checks do not execute this live quorum
acceptance. Only a manually executed deployment workflow against the two
separately controlled Cloudflare accounts can provide that evidence. A green
CI result alone must not be represented as live witness acceptance.
