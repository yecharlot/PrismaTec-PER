# PER Cloudflare SQLite persistence

This service exposes PER's transactional datastore through Cloudflare Workers and SQLite-backed Durable Objects. It deliberately does not use Workers Containers.

## Architecture

- A Cloudflare Worker authenticates requests and routes them to a Durable Object selected by logical namespace.
- Each namespace is one SQLite-backed Durable Object. Keep `blocks` and `dht` separate so their traffic and retention can be managed independently.
- The Go PER node remains the libp2p/DHT/Bitswap process and connects to this service using `NewCloudflareDatastore(endpoint, token, namespace)`.
- Run the Go networking process on an independently managed host (for example, the existing OCI Always Free deployment) or locally. Durable Objects provide persistence; they do not execute the Go libp2p host.

## Deploy

1. Create a Cloudflare API token with permission to deploy Workers and manage Durable Objects for the target account.
2. In the GitHub repository environment `cloudflare-production`, configure:
   - `CLOUDFLARE_API_TOKEN`
   - `CLOUDFLARE_ACCOUNT_ID`
   - `PER_PROVIDER_STORAGE_TOKEN` (long random secret used by the PER node)
3. Run the GitHub Actions workflow **Deploy PER provider to Cloudflare** manually.
4. The Worker URL becomes the datastore endpoint. Configure the Go node with:
   - `PER_PROVIDER_STORAGE_ENDPOINT=https://<worker-domain>`
   - `PER_PROVIDER_STORAGE_TOKEN=<same secret>`
   - use separate datastore namespaces `blocks` and `dht`.

Never commit the token or paste it into chat.

## Quota-aware behavior

- No polling, cron triggers, alarms, or always-open WebSockets.
- The public `/health` endpoint does not activate a Durable Object.
- Requests are authenticated before creating or activating a Durable Object.
- Writes are grouped into atomic SQL transactions through `/batch`.
- Prefix scans use an indexed primary-key range and keyset pagination (4 entries per page, bounding memory even when a value approaches the 4 MiB limit).
- Values are capped at 4 MiB and batches at 512 operations / 8 MiB request body.
- Blocks and DHT records use separate namespaces, allowing independent retention and traffic budgets.
- No automatic retry loop is used for quota-exceeded responses. The caller must surface backpressure and retry after the quota window resets.

Cloudflare free-tier limits remain enforced by Cloudflare. This implementation reduces avoidable operations; it does not bypass platform quotas. Configure account-level spending limits and alerts in Cloudflare before any paid-plan upgrade.

## Persistence and security notes

- SQLite transactions make each batch atomic within one namespace/DO.
- PER conditional checks are evaluated in the same transaction as the writes.
- Private blocks are denied by the public block retrieval endpoint.
- The worker exposes no unauthenticated provider status, identity fingerprint, or internal storage metadata.
- A Durable Object namespace is not an unlimited global IPFS store. Free-plan account storage is bounded; monitor storage and define a retention/backup policy.
