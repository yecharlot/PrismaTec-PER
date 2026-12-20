# Render-hosted full PER node (Cloudflare Durable Objects storage)

This deployment runs the full `cmd/per-local-ipfs-node` runtime on Render. It does **not** run a Cloudflare Container. Render supplies compute and a public WebSocket transport; Cloudflare Durable Objects remain the remote persistence backend.

## Network transport

Set `PER_PROVIDER_RENDER_WSS=true`. The node then:

- Listens on `/ip4/0.0.0.0/tcp/$PORT/ws` (Render supplies `PORT`, normally 10000).
- Announces `/dns4/$RENDER_EXTERNAL_HOSTNAME/tcp/443/wss`.
- Keeps the administrative HTTP/MCP listener loopback-only.
- Does not require inbound UDP or a publicly exposed raw TCP port.

Render terminates public TLS and forwards WebSocket upgrades to the service's HTTP port. WSS is the externally dialable libp2p transport. The node's stable PeerID is derived from `PER_PROVIDER_IDENTITY_SEED`; preserve that secret across deployments.

## Required Render environment

| Variable | Value |
|---|---|
| `PER_PROVIDER_RENDER_WSS` | `true` |
| `PER_PROVIDER_STORAGE_MODE` | `cloudflare` |
| `PER_PROVIDER_DHT_STORAGE_MODE` | `cloudflare` |
| `PER_PROVIDER_STORAGE_ENDPOINT` | `https://per-do-sqlite-store.lhmolam-877.workers.dev` |
| `PER_PROVIDER_STORAGE_TOKEN` | Secret: existing Cloudflare Worker bearer token |
| `PER_PROVIDER_IDENTITY_SEED` | Secret: unique, stable seed for this Render node |

Render supplies `PORT` and `RENDER_EXTERNAL_HOSTNAME`. Do not manually set them.

Optional:

- `PER_ADMIN_TOKEN` and `PER_MCP_TOKEN` must be supplied together if the loopback-only node admin/MCP service is enabled. Do not bind this listener to `0.0.0.0` or expose it through Render's public HTTP port.
- `PER_ANS_BOOTSTRAP_PEERS` enables the separate global PER ANS Kademlia network when trusted PER bootstrap multiaddresses are available.
- `PER_PROVIDER_CUSTODY_ALLOWLIST` controls RootCID-scoped entity recovery. Without it, entity recovery remains fail-closed.

Never commit the identity seed, Cloudflare token, or admin/MCP tokens. Back up the identity seed securely: changing it creates a different PeerID and node identity.

## Build and service configuration

- Repository: `https://github.com/yecharlot/PrismaTec-PER`
- Branch: `main` after this change is merged.
- Runtime: Docker
- Dockerfile path: `deploy/render/Dockerfile.per-node`
- Docker context: repository root (`.`)
- Service type: Web Service (needed for public WSS ingress)
- Initial plan: Free for the bounded connectivity experiment; expect spin-down/restarts and no persistent local filesystem.
- Region: Frankfurt is the preferred test region for the laptop/operator; phone connectivity must be measured from the real network.

All block data and the public Amino DHT datastore are configured to use Cloudflare DO. The local `/tmp` directory is disposable. The dedicated PER ANS Kademlia datastore is currently local Pebble and may need to bootstrap again after a restart; it is not represented as Cloudflare-durable.

## Validation sequence

1. Confirm the Render service is live and reports its stable PeerID and WSS multiaddress.
2. Connect laptop and phone to the exact WSS multiaddress and verify the PeerID, not just HTTP health.
3. Upload a unique CID from the laptop; fetch it from the phone and Render node using the explicit-peer route and verify identical bytes/CID.
4. Repeat in the reverse direction and verify each receiving datastore reports the expected storage scope.
5. Restart the Render service and verify the PeerID is unchanged and the Cloudflare-backed CID remains retrievable.
6. Disconnect and reconnect peers; capture peer counts, DHT routing table, connection direction and errors.
7. Test ANS only after trusted bootstrap peers are configured. Do not infer global ANS readiness from public Amino DHT connectivity.

A live Render service is not created by this document. Deploy only after the Render workspace is active and the required secrets have been set.
