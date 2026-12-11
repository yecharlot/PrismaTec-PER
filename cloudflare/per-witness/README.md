# PER external rollback witness

Dedicated Cloudflare Worker + SQLite-backed Durable Object for RootCID custody high-water checkpoints. It is separate from the ordinary PER persistence Worker.

## Protocol

### Publish (authority -> witness)

POST `/v1/checkpoint` with schema version, RootCID, authority PeerID, sequence, head CID, fresh nonce and authority Ed25519 signature. The signature covers canonical JSON in this exact field order: `schema_version, root_cid, authority_peer_id, sequence, head_cid, nonce`.

The Worker verifies the signature against `WITNESS_AUTHORITY_KEYS`, then the Durable Object atomically stores a monotonic high-water tuple. Lower sequence values and same-sequence conflicting heads return HTTP 409. An identical tuple is idempotent. Successful responses contain a nonce-bound receipt signed by the witness key.

### Read (consumer -> witness)

GET `/v1/checkpoint?root_cid=...&authority_peer_id=...&nonce=...`. An initialized object returns status `read`; an object with no persisted high-water row returns status `uninitialized`. Both responses are signed and nonce-bound. PER consumers accept only `read`, so an uninitialized witness fails closed even when the valid bootstrap tuple is sequence 0 / empty head. Consumers must pin the witness public key and service ID and verify the signature and nonce.

The Go runtime client is `runtime.HTTPRollbackWitness`. For authority writes, construct the ledger with `NewWitnessedSignedCustodyAuthorizer`. Its append path publishes the candidate checkpoint to the witness first and commits the local Pebble batch only after verifying the witness receipt. If the process stops after the witness commit but before the local commit, the witness remains ahead, authorization fails closed, and retrying the exact same signed statement completes the local write idempotently. Do not use the legacy `NewSignedCustodyAuthorizer` for an authority that claims witnessed-write guarantees.

Configure authority sync with `RegisterCustodyLedgerSyncWithWitness` and consumers with `NewFreshSignedCustodyAuthorizerWithWitness`; authorization succeeds only when the freshly synchronized local head exactly matches the independently signed witness high-water mark. Witness errors, stale authority snapshots and mismatches fail closed.

## Multi-witness production configuration

A single witness protects against authority-store rollback only while that witness's own state remains trustworthy. Production custody now supports `QuorumRollbackWitness`: configure at least two `HTTPRollbackWitness` members with different service IDs and Ed25519 signing keys, deployed in two separately administered Cloudflare accounts with independently managed backup and restore procedures. The runtime requires every member to acknowledge a write and requires all signed reads to return the exact same RootCID/authority/sequence/head tuple. A missing or divergent member denies custody decisions. Partial publication is retry-safe.

Use the same verified bootstrap tuple on both services. Do not deploy both members under the same Cloudflare account or share their signing keys and backup lifecycle. For this phase, both witnesses run only on Cloudflare, in two separately controlled accounts. This separates account administration and credentials but does not provide protection against a Cloudflare-wide outage or provider-level failure.

## Deployment configuration

- Deploy this Worker separately from `cloudflare/per-persistence`, with its own Durable Object namespace.
- For this phase, deploy the two witnesses in separately administered Cloudflare accounts, with separate Durable Object namespaces, endpoints, signing keys, credentials, bootstrap anchors and backup/restore procedures. Both remain within Cloudflare's shared provider failure domain.
- Provision `WITNESS_SERVICE_ID` as a Worker secret; each independent witness must have a different value.
- Provision `WITNESS_BOOTSTRAP_CHECKPOINTS` as a Worker secret containing the independently verified RootCID/authority anchor map.
- `WITNESS_BOOTSTRAP_CHECKPOINTS` must contain an operator-verified initial checkpoint for every RootCID/authority pair, keyed as `RootCID|AuthorityPeerID` and containing exact `sequence` and `head_cid` values. The Worker refuses the first write for a pair unless it exactly matches this anchor. Verify the anchor against the independently recovered, complete signed ledger before provisioning it; never seed it from an untrusted/restored authority snapshot.
- Set `WITNESS_AUTHORITY_KEYS` to a JSON object mapping each trusted authority PeerID to its raw Ed25519 public key encoded as base64.
- Set `WITNESS_PRIVATE_KEY_PKCS8` to the witness-only Ed25519 private key in base64 PKCS#8 form.
- Pin the corresponding raw Ed25519 public key and service ID in every Go consumer. Never trust a key or service identity supplied by the authority or an HTTP response.
- Set secrets with Wrangler; never commit secrets or paste them into chat.
- `HTTPRollbackWitness.FailureDomain` must identify the real Cloudflare account and backup domain (for example, `cloudflare/account-a` and `cloudflare/account-b`). The Go quorum rejects duplicate service IDs, signing keys, or declared failure-domain labels. The labels are operator assertions and must be independently audited.
- The manual deployment and live acceptance workflow is `.github/workflows/per-witness-deploy.yml`. It expects two distinct Cloudflare account IDs, separate tokens, signing keys, service IDs, bootstrap maps and public URLs. It runs live signature/read, rollback and fork probes after deployment. Configure the required GitHub Actions secrets and variables before dispatching it. Set `PER_WITNESS_ALLOW_INITIAL_BOOTSTRAP=true` only for the first initialization, when the expected sequence/head exactly equals the independently verified bootstrap anchor. The signed read response distinguishes an uninitialized Durable Object from an initialized sequence-zero checkpoint. The smoke test writes the exact bootstrap tuple only when the object reports `uninitialized`, then reads it back and verifies the signed `read` receipt. It never repairs or advances an initialized witness. Immediately after first initialization, set the variable to `false`; later runs fail if either endpoint is uninitialized, behind or differs from the expected current checkpoint. Advance checkpoints only through a legitimate witnessed PER runtime append. Update the expected current sequence/head variables only from independently verified ledger evidence.

## Operational limitations

This is an implementation candidate, not evidence of an independent production deployment. The Durable Object uses transactional SQLite storage and commits the monotonic tuple before signing a receipt. That does not by itself prove an independently administered failure domain or protect a restored witness database from rollback. Before production acceptance, deploy at least two independently controlled witness instances, test process/deployment restart persistence and crash windows on both, perform backup/restore drills on each, and verify that restoring either one to an older checkpoint makes the runtime fail closed against the still-current second witness. Record witness identity, checkpoint and signed receipt as machine-readable evidence, and observe retention/availability over time.


## Cloudflare-native persistence and restore drill

Cloudflare SQLite-backed Durable Objects provide point-in-time recovery (PITR) for the previous 30 days. A Durable Object can capture its current storage bookmark with `ctx.storage.getCurrentBookmark()`; an operator-controlled recovery path can schedule restoration with `ctx.storage.onNextSessionRestoreBookmark(bookmark)` and restart the object with `ctx.abort()`. Cloudflare also documents exporting a Durable Object SQLite database with `cf durable-objects export --worker <worker> --class <class> --name <object-name>`.

These platform capabilities are not yet a completed PER operational restore drill. Before acceptance, the deployment must provide a separately authenticated, audited operator procedure for capturing and restoring a bookmark (never expose it through the public checkpoint API). The drill must:

1. Record each witness service ID, account ID, current checkpoint tuple, and current bookmark.
2. Advance the authority and confirm that both witnesses acknowledge the same newer tuple.
3. Restore witness A to its pre-advance bookmark while witness B remains current.
4. Confirm that a fresh quorum read fails closed and no custody authorization is issued.
5. Recover witness A to the current state using a controlled forward recovery procedure, then confirm exact tuple convergence and successful authorization.
6. Repeat with witness B as the restored member; retain signed receipts, request/response evidence, bookmarks, timestamps, and restore results.

PITR is limited to the documented 30-day window and remains a Cloudflare-managed recovery feature. It does not create provider-level independence. The two-account design still shares Cloudflare's provider failure domain. Do not infer backup retention or successful restore from a green CI run or a database export alone.
