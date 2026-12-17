# PER public IPFS provider on Cloudflare

This deployment keeps the PER libp2p provider in the existing Go executable and uses a Cloudflare Durable Object as its lifecycle and durable control plane.

## Responsibilities

- Durable Object SQLite storage records the canonical public hostname, a SHA-256 fingerprint of the identity secret, PeerID, advertised content CID, and last process-start time. The private identity seed itself remains a Worker secret and is never written to DO storage.
- The Durable Object starts and monitors the Go Container, restores its runtime configuration, and schedules a recovery alarm every four hours. It sets a five-hour inactivity timeout so the provider can remain available between alarms.
- The Go Container runs the existing native libp2p host, public Amino DHT router, and Bitswap engine.
- Public WebSocket upgrades are forwarded to the libp2p listener on TCP port 10000. Health and status are served on port 8080. The public multiaddress advertises the Worker hostname over WSS.
- The stable libp2p private key is supplied as the Worker secret `PER_PROVIDER_IDENTITY_SEED`; it is never returned by the status endpoint.

## Important durability boundary

Durable Object SQLite is now authoritative for both the PER block store (CID blocks, pins, entity manifests/history and outbox keys) and the public Amino DHT datastore. They use separate Durable Object instances. The Go `CloudflareDatastore` adapter preserves atomic batch/conditional-commit semantics; PER verifies block CIDs on read. Container-local Pebble paths remain only for non-Cloudflare deployments.

The storage API rejects values larger than 4 MiB (below Cloudflare's 8 MiB SQL row/value ceiling), and each SQLite-backed Durable Object has a finite platform storage limit (10 GB on Workers Paid; lower on Free). This is suitable for a modest provider/probe workload, not an unlimited global block archive. DHT routing tables and transient in-memory routing state are rebuilt by libp2p after restart; persisted DHT datastore records survive and provider records are re-announced.

## Deploy

Requirements: a Cloudflare account with Workers Paid / Containers access, Docker available locally, and Wrangler 4.136.0 or newer.

1. Configure the identity secret: `npx wrangler secret put PER_PROVIDER_IDENTITY_SEED`
2. Configure a separate high-entropy storage adapter secret: `npx wrangler secret put PER_PROVIDER_STORAGE_TOKEN`
3. Reuse both secrets across deployments. The identity secret preserves PeerID; the storage token authorizes the provider's internal datastore API.
4. Optional: configure `PER_PROVIDER_PUBLIC_HOST` if the advertised host should be pinned.
5. Deploy from the repository root:
   `npx wrangler deploy --config wrangler.jsonc`

The first provider request starts the Container. The Worker routes authenticated `/v1/{blocks|dht}/...` requests to the SQLite-backed `PERStore` Durable Objects. The provider lifecycle Durable Object pins the public host and identity-secret fingerprint, persists the PeerID/CID, and schedules periodic recovery. If the identity secret changes after first use, startup fails closed rather than silently rotating the PeerID. The Container uses outbound Internet access for Amino DHT and Bitswap. The four-hour alarm is intended to keep the five-hour inactivity window refreshed; it does not guarantee uninterrupted availability.

## Smoke checks

- `GET /_per/status` reports provider lifecycle state, identity fingerprint, persisted PeerID/CID, and Container running status.
- Authenticated storage operations use `/v1/blocks/{get,get-public,query,batch}` and `/v1/dht/{get,query,batch}`; requests without the bearer token are rejected.
- `GET /health` checks the Go provider control server.
- `GET /status` reports the current PeerID and synthetic probe CID. Its `started` status confirms process startup, not successful public DHT publication.
- A libp2p WebSocket client must connect through the Worker hostname and retrieve the advertised CID before the provider is considered network-ready.

No deployment or Cloudflare account changes are performed by adding these source files.

## Cost and availability

Cloudflare Containers requires an eligible paid Workers plan. A continuously available libp2p provider consumes Container runtime and outbound network resources; the alarm-based restart strategy can therefore incur ongoing usage charges. This branch has not been deployed, and no Cloudflare plan, billing setting, secret, or resource has been changed.
