# PER Cloudflare Durable Objects persistence adapter

## Current implementation

The deployed service is the Worker in cloudflare-do/, named per-do-sqlite-store. It routes authenticated HTTP requests to one SQLite-backed Durable Object per logical namespace. It does not use Workers Containers.

The Go adapter is runtime/cloudflare_datastore.go; mirror behavior is implemented in runtime/mirrored_datastore.go. The Worker is a generic key/value transaction service. PER/Go remains responsible for CIDs, records, entity identity, authorization, commit construction, Outbox semantics, recovery and libp2p networking.

## Request model

- GET /health: health response; does not activate a Durable Object.
- Authenticated /v1/<namespace>/get, get-public, query and batch.
- batch evaluates conditional checks and writes/deletes inside one SQLite transaction.
- Query pagination is keyset-based and bounded to four entries per page.
- Value limit: 4 MiB. Batch request body: 8 MiB. Batch operations/checks: up to 512.
- Private-block markers are checked by get-public; private blocks are not served through the public-block path.
- No polling, cron, alarms or permanently open WebSockets are used.

A namespace is a separate Durable Object and transaction domain. Entity blocks and DHT state should remain in separate namespaces. Cloudflare does not run a Go/libp2p node and is not a DHT, Bitswap provider, relay or consensus service.

## Deployment and credentials

The repository workflow Deploy PER provider to Cloudflare deploys the Worker. The GitHub environment cloudflare-production contains deployment credentials. The Worker also requires the PER storage bearer token. Never place tokens in repository files, shell history, Gists, issues or chat.

The endpoint currently documented for the laptop node is:

```text
https://per-do-sqlite-store.lhmolam-877.workers.dev
```

This document does not expose or reproduce secret values.

## Go provider modes

- pebble: local default; Cloudflare is not contacted.
- cloudflare: remote DO datastore is authoritative.
- mirror: Cloudflare commits first; Pebble is written second as a local replica.

Entity and DHT stores have independent selectors. DHT defaults to Pebble even when entity storage is remote. Credentials do not change the default mode.

Mirror is not a distributed transaction. A remote commit followed by local replica failure returns a partial-commit error. Reads prefer Cloudflare; Pebble fallback is limited to remote transport failures, not authoritative not-found or authorization failures. Public block reads fail closed when privacy status cannot be established remotely.

## Quota-aware behavior and limits

- No background polling or periodic Worker activity.
- Health checks do not instantiate a Durable Object.
- Authentication is checked before DO routing.
- Batch writes are grouped in SQLite transactions.
- Prefix scans use indexed key ranges and keyset pagination.
- No automatic quota-exhaustion retry loop.
- Account plan quotas and storage limits still apply; this design reduces avoidable traffic but does not bypass quotas.

## Validation boundary

A successful health check validates the Worker endpoint only. Authenticated smoke tests validate key/value operations. The live mirror recovery workflow validates the configured integration path when run successfully. None of these alone proves physical laptop node reachability, global IPFS availability, multi-region replication or consensus.
