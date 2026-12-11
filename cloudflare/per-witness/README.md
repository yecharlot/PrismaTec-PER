# PER external rollback witness (deployment candidate)

This is a dedicated Cloudflare Worker and Durable Object service for monotonic
RootCID custody checkpoints. It is intentionally separate from
`cloudflare/per-persistence`; it must be deployed as a separate Worker with a
separate Durable Object namespace. For a genuine independent failure domain,
deploy it under a separately controlled Cloudflare account or provider and
back up its state under a separate administrative boundary.

## Protocol v1

POST `/v1/checkpoint` with JSON fields:

- `schema_version`: 1
- `root_cid`, `authority_peer_id`
- `sequence`, `head_cid`
- `nonce`: fresh random challenge (base64 recommended)
- `authority_signature`: base64 Ed25519 signature over the canonical JSON
  object containing the first six fields except this signature.

The Worker verifies the authority signature against the operator-provisioned
`WITNESS_AUTHORITY_KEYS` JSON map (PeerID to base64 raw Ed25519 public key).
The Durable Object atomically persists a strictly monotonic high-water tuple
per RootCID and authority PeerID. Lower sequence values and same-sequence
different heads are rejected. Equal tuples are idempotent. Successful replies
include a witness Ed25519 signature over the receipt fields and nonce.

## Required secrets and bindings

- Durable Object binding `PER_WITNESS` and SQLite migration `v1`.
- `WITNESS_AUTHORITY_KEYS`: JSON map of explicitly trusted authority PeerIDs
  to raw Ed25519 public keys encoded as base64.
- `WITNESS_PRIVATE_KEY_PKCS8`: base64 PKCS#8 Ed25519 private key. Keep this
  key exclusive to the witness service; pin its public key in PER consumers.
- `WITNESS_SERVICE_ID`: stable operator-defined witness identity.

Set secrets with Wrangler; never commit them or paste them into chat.

## Security boundary and remaining work

This is an implementation candidate, not proof of independent custody.
Cloudflare account, Worker, DO namespace, key custody, backup and operational
administration must be separated from the authority service. The witness
currently has no authenticated read/attestation endpoint for consumers to
challenge the latest high-water mark independently, no witness backup
anti-rollback mechanism, no rotation/recovery procedure, and no availability
or retention evidence. Do not use it as a production authorization gate until
the Go client verifies receipts and freshness, adversarial tests cover crash
windows/rollback/forks, and an independently administered deployment is
observed operationally.
