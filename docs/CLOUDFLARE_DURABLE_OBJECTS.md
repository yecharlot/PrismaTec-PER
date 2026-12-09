# PER Cloudflare Durable Objects persistence adapter

This adapter runs PER's existing Go persistence engine over a remote go-datastore
backed by one SQLite-backed Cloudflare Durable Object per configured namespace.

## Authority boundary

- PER/Go computes and validates CIDv1 blocks, signed records, RootCID history,
  version progression, custody and authorization, outbox leases, private-block
  policy, evidence, revocations, backup/restore and entity DAG installation.
- The Worker does not create identities, sign records, authorize transitions,
  select custodians, or advance RootCID/version state.
- The Worker accepts authenticated key/value reads and atomic batches only.
  A namespace identifies one Durable Object and one transaction domain.

## Deploy

From cloudflare/per-persistence, install Wrangler, authenticate, set the secret
with: wrangler secret put PER_ADAPTER_TOKEN, then deploy with: wrangler deploy.
The Worker initializes its SQLite table on first use. Production requires HTTPS.
Keep the token in Cloudflare secrets and rotate it periodically.

## Configure PER

Use provider cloudflare-do in PersistenceConfig:
- Endpoint: deployed Worker origin.
- Token: the PER_ADAPTER_TOKEN secret.
- Options["namespace"]: stable application-specific namespace.

Do not share a namespace between unrelated environments or tenants.

## Guarantees and operational limits

The same PER engine is used for native and Cloudflare stores. Every datastore
batch is committed inside Durable Object transactionSync, preserving the atomic
boundary used by PER record + outbox + head/index writes. PER retains all semantic
authority; Cloudflare is a storage substrate, not a consensus service.

A timeout after sending a batch can leave the caller uncertain whether it committed.
Recover from PER's durable head and outbox; do not invent a new entity identity or
authority. The adapter does not claim cross-namespace atomicity, distributed
consensus, or synchronous multi-region replication. Validate against a live
Cloudflare deployment and account quotas before production use.
