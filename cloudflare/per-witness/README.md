# PER external rollback witness

Dedicated Cloudflare Worker + SQLite-backed Durable Object for RootCID custody high-water checkpoints. It is separate from the ordinary PER persistence Worker.

## Protocol

### Publish (authority -> witness)

POST `/v1/checkpoint` with schema version, RootCID, authority PeerID, sequence, head CID, fresh nonce and authority Ed25519 signature. The signature covers canonical JSON in this exact field order: `schema_version, root_cid, authority_peer_id, sequence, head_cid, nonce`.

The Worker verifies the signature against `WITNESS_AUTHORITY_KEYS`, then the Durable Object atomically stores a monotonic high-water tuple. Lower sequence values and same-sequence conflicting heads return HTTP 409. An identical tuple is idempotent. Successful responses contain a nonce-bound receipt signed by the witness key.

### Read (consumer -> witness)

GET `/v1/checkpoint?root_cid=...&authority_peer_id=...&nonce=...`. The response contains the latest tuple (or sequence 0 / empty head before initialization), service ID, echoed nonce and Ed25519 witness signature. Consumers must pin the witness public key and service ID and verify the signature and nonce.

The Go runtime client is `runtime.HTTPRollbackWitness`. Configure the authority host with `RegisterCustodyLedgerSyncWithWitness`; it publishes its current checkpoint before returning a ledger sync response. Configure consumers with `NewFreshSignedCustodyAuthorizerWithWitness`; authorization succeeds only when the freshly synchronized local head exactly matches the independently signed witness high-water mark. Witness errors, stale authority snapshots and mismatches fail closed.

## Deployment configuration

- Deploy this Worker separately from `cloudflare/per-persistence`, with its own Durable Object namespace.
- For a genuinely independent failure domain, use a separately administered Cloudflare account or another provider, with separate backups and key custody.
- `WITNESS_SERVICE_ID` is a stable public identity configured in `wrangler.toml`.
- Set `WITNESS_AUTHORITY_KEYS` to a JSON object mapping each trusted authority PeerID to its raw Ed25519 public key encoded as base64.
- Set `WITNESS_PRIVATE_KEY_PKCS8` to the witness-only Ed25519 private key in base64 PKCS#8 form.
- Pin the corresponding raw Ed25519 public key and service ID in every Go consumer. Never trust a key or service identity supplied by the authority or an HTTP response.
- Set secrets with Wrangler; never commit secrets or paste them into chat.

## Operational limitations

This is an implementation candidate, not evidence of an independent production deployment. The witness still needs adversarial integration tests, a separately protected backup/restore strategy, key rotation/recovery procedures, and observed availability/retention. A restored or rolled-back witness database could itself lose its high-water mark; do not claim anti-rollback assurance until that separate failure mode is addressed and tested.
