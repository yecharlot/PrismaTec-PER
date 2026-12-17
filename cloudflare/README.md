# PER public IPFS provider on Cloudflare

This deployment keeps the PER libp2p provider in the existing Go executable and uses a Cloudflare Durable Object as its lifecycle and durable control plane.

## Responsibilities

- Durable Object SQLite storage records the canonical public hostname, a SHA-256 fingerprint of the identity secret, PeerID, advertised content CID, and last process-start time. The private identity seed itself remains a Worker secret and is never written to DO storage.
- The Durable Object starts and monitors the Go Container, restores its runtime configuration, and schedules a recovery alarm every four hours. It sets a five-hour inactivity timeout so the provider can remain available between alarms.
- The Go Container runs the existing native libp2p host, public Amino DHT router, and Bitswap engine.
- Public WebSocket upgrades are forwarded to the libp2p listener on TCP port 10000. Health and status are served on port 8080. The public multiaddress advertises the Worker hostname over WSS.
- The stable libp2p private key is supplied as the Worker secret `PER_PROVIDER_IDENTITY_SEED`; it is never returned by the status endpoint.

## Important durability boundary

Durable Object SQLite persists provider metadata and lifecycle state. The current Go provider still writes its Pebble block store and DHT datastore to the Container filesystem, which is ephemeral. The current payload is a synthetic public-network probe and is recreated at startup. This branch therefore does **not** yet claim durable storage of arbitrary IPFS blocks across Container replacement.

The next storage phase must add R2-backed block persistence (or a verified R2 mount) and test CID integrity after Container replacement. Do not use Container snapshots as the sole durable block store. The DHT datastore is also local and will be rebuilt after replacement; provider records must be re-announced.

## Deploy

Requirements: a Cloudflare account with Workers Paid / Containers access, Docker available locally, and Wrangler 4.136.0 or newer.

1. Configure the secret (do not commit it):
   `npx wrangler secret put PER_PROVIDER_IDENTITY_SEED`
2. Supply a long random value. Reuse the same value for every deployment of this provider to preserve its PeerID.
3. Optional: configure `PER_PROVIDER_PUBLIC_HOST` as a Worker variable if the advertised host should be pinned instead of using the first request host.
4. Deploy from the repository root:
   `npx wrangler deploy --config wrangler.jsonc`

The first request starts the Container. The Durable Object pins the public host and identity-secret fingerprint, persists the provider PeerID/CID, and schedules periodic recovery. If the identity secret changes after first use, startup fails closed rather than silently rotating the PeerID. The Container uses outbound Internet access for Amino DHT and Bitswap. The four-hour alarm is intended to keep the five-hour inactivity window refreshed; it does not guarantee uninterrupted availability.

## Smoke checks

- `GET /_per/status` reports Durable Object state, identity fingerprint, persisted PeerID/CID, and Container running status.
- `GET /health` checks the Go provider control server.
- `GET /status` reports the current PeerID and synthetic probe CID. Its `started` status confirms process startup, not successful public DHT publication.
- A libp2p WebSocket client must connect through the Worker hostname and retrieve the advertised CID before the provider is considered network-ready.

No deployment or Cloudflare account changes are performed by adding these source files.

## Cost and availability

Cloudflare Containers requires an eligible paid Workers plan. A continuously available libp2p provider consumes Container runtime and outbound network resources; the alarm-based restart strategy can therefore incur ongoing usage charges. This branch has not been deployed, and no Cloudflare plan, billing setting, secret, or resource has been changed.
