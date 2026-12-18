# Running a PER node on a laptop

This launcher runs the Go/libp2p provider directly on Linux. It does not require Render, a paid VM, Docker or a public hostname.

## Requirements and start

- Linux (Kubuntu/Ubuntu-compatible distributions).
- Go 1.26 or newer and OpenSSL.
- Internet for public Amino DHT bootstrap; mDNS is used for LAN discovery.

```sh
chmod +x scripts/run-local-per-node.sh
./scripts/run-local-per-node.sh
```

The first run creates .per-node/identity.seed with restrictive permissions. It deterministically derives the Ed25519 libp2p identity. Keep it private and backed up; do not regenerate it if the PeerID must remain stable. Pebble data lives under .per-node/data/. Keep the terminal open; Ctrl+C shuts down gracefully.

The launcher limits Go build parallelism and Bitswap concurrency for modest hardware.

## Independent storage selectors

Entity/block storage uses PER_PROVIDER_STORAGE_MODE:

- pebble (default): local Pebble is authoritative.
- cloudflare: Cloudflare Durable Object SQLite is authoritative.
- mirror: Cloudflare is commit authority; local Pebble is replica.

The DHT datastore has a separate PER_PROVIDER_DHT_STORAGE_MODE, also defaulting to pebble. Leaving it unset prevents high-churn DHT records from consuming Cloudflare quotas when entity blocks use a remote mode. Cloudflare DHT namespaces are isolated per peer by default.

Cloudflare modes require both PER_PROVIDER_STORAGE_ENDPOINT and PER_PROVIDER_STORAGE_TOKEN. Supplying credentials alone does not activate remote storage. Example:

```sh
export PER_PROVIDER_STORAGE_ENDPOINT="https://per-do-sqlite-store.lhmolam-877.workers.dev"
read -rsp "Cloudflare storage token: " PER_PROVIDER_STORAGE_TOKEN
echo
export PER_PROVIDER_STORAGE_TOKEN
export PER_PROVIDER_STORAGE_MODE="mirror"
./scripts/run-local-per-node.sh
```

Never put tokens in shell history, source code, Gists, issues or chat.

## Mirror semantics and quota safety

Mirror commits to Cloudflare first, then Pebble. They do not share a distributed transaction. If the remote commit succeeds and the local replica fails, PER returns MirrorCommitError; the transition may already be committed remotely. Recover from Cloudflare before retrying. Replica reconciliation is not automatic and complete.

Cloudflare requests, SQL reads/writes and storage remain subject to the account plan. No billing upgrade is performed by the launcher. DHT defaults to Pebble to conserve quota.

## What startup proves

The startup log prints PeerID and listening multiaddresses. PER_LOCAL_NODE_DHT_READY means the node joined public Amino DHT and announced its synthetic probe. It does not prove inbound reachability, cross-WAN Bitswap retrieval or entity recovery from a second physical machine.

A previous local verification retrieved a CID from another process on the same laptop using public Amino provider discovery and Bitswap. This is process-to-process evidence, not physical multi-host/WAN validation. A UDP receive-buffer warning may be non-fatal if DHT readiness and transfer succeed; record it nonetheless.

## Data and safety

- Do not delete .per-node/identity.seed or .per-node/data/ if identity and local data must persist.
- Do not publish identity seed or Cloudflare token.
- The node is a process, not a system service.
- No paid service, billing plan, firewall rule, router configuration or relay is changed automatically.
- No relay is provisioned by the launcher.
