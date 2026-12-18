# Running a PER node on a laptop

This launcher runs the Go/libp2p provider directly on a Linux laptop. It does
not require Render, a paid VM, Docker, or a public hostname.

## Requirements

- Linux (the current launcher is intended for Kubuntu/Ubuntu and compatible distributions).
- Go 1.26 or newer and OpenSSL.
- An Internet connection for public IPFS Amino DHT bootstrap. LAN discovery uses mDNS.

## Start

From a clone of this repository:

```sh
chmod +x scripts/run-local-per-node.sh
./scripts/run-local-per-node.sh
```

The first run creates `.per-node/identity.seed` with restrictive permissions.
Keep this file private and backed up: it deterministically derives the node's
Ed25519 libp2p identity. Do not regenerate it if the node is meant to retain
its PeerID. The local Pebble stores live under `.per-node/data/`.

The launcher limits Go build parallelism and Bitswap concurrency for modest
hardware. Keep the terminal open while the node runs; Ctrl+C performs a
graceful shutdown. The process can be restarted with the same identity and
data directory.

## Storage backends: Pebble, Cloudflare, or mirror

Pebble and Cloudflare are selectable without changing PER entity code. Set
`PER_PROVIDER_STORAGE_MODE` to:

- `pebble` (default): local Pebble is the authoritative block/entity store.
- `cloudflare`: the Cloudflare Durable Object SQLite namespace `blocks` is
  authoritative; the node needs network access to the Worker.
- `mirror`: Cloudflare is authoritative and local Pebble is a durable replica.
  Each batch commits to Cloudflare first, then Pebble. Reads prefer Cloudflare;
  Pebble is used only when the remote transport is unavailable. A remote
  not-found or authorization error is not hidden by stale local data.

To configure Cloudflare, supply the existing endpoint and token locally:

```sh
export PER_PROVIDER_STORAGE_ENDPOINT="https://per-do-sqlite-store.lhmolam-877.workers.dev"
read -rsp "Cloudflare storage token: " PER_PROVIDER_STORAGE_TOKEN
echo
export PER_PROVIDER_STORAGE_TOKEN
export PER_PROVIDER_STORAGE_MODE="mirror"
./scripts/run-local-per-node.sh
```

The DHT datastore has an independent selector, `PER_PROVIDER_DHT_STORAGE_MODE`,
with the same values. It defaults to `pebble` to keep frequently changing
routing/provider records local and conserve Cloudflare request and write quotas.
Set it explicitly to `cloudflare` or `mirror` when remote DHT persistence is
needed. For example, entity blocks can run in mirror mode while DHT state stays
local by leaving this variable unset.

Cloudflare DHT state is isolated per peer by default: its namespace is
`dht-<PeerID>`. Set `PER_PROVIDER_DHT_NAMESPACE` only when intentionally
reusing a namespace (for example, to migrate an older single-node deployment
that used the legacy `dht` namespace). Do not share one DHT namespace between
independent peers; their local routing/provider records are not a shared
global DHT database.

If the laptop already has Pebble data that must be seeded into Cloudflare before
switching to mirror mode, set `PER_PROVIDER_STORAGE_SEED_FROM_PEBBLE=true` for
the first mirror startup. PER copies only keys absent from Cloudflare, uses
conditional writes, and never overwrites an existing remote value. It applies
to both the block and DHT stores when both are in mirror mode. This is an
explicit one-time operation because it consumes Cloudflare requests and write
quota; unset it after successful migration. A concurrent remote write makes
the migration stop safely; rerun it after checking the authoritative store.

### Mirror consistency and failure handling

Cloudflare is the commit authority in mirror mode. The two stores do not share
a distributed transaction. If Cloudflare commits but the Pebble replica write
fails, the runtime returns a `MirrorCommitError`: the transition may already
be committed remotely. Do not blindly retry it; inspect/recover the entity from
the authoritative Cloudflare store first. The next successful writes do not
automatically repair every old replica key, so a full replica reconciliation
tool remains future work. If Cloudflare is unavailable, reads may fall back to
Pebble, but writes fail rather than creating a second, conflicting authority.

After this change is merged, the repository Actions workflow
`Cloudflare mirror live recovery` can run both the live Cloudflare persistence
test and the fresh-Pebble mirror recovery test using the existing
`cloudflare-production` GitHub environment secret. It is manual
(`workflow_dispatch`) and does not deploy or modify the Worker.

Both Cloudflare variables are required for `cloudflare` and `mirror` modes.
Enter the token interactively with `read -s` as shown above; do not put it in shell command history, this repository, a Gist, or a public issue.
Cloudflare usage remains subject to the account's plan limits. No paid upgrade
or billing change is performed by this node.

## NAT and relay behavior

The node enables AutoNAT v2, opportunistic hole punching, and router-assisted
port mapping. These mechanisms do not guarantee inbound reachability. If the
laptop is behind restrictive NAT or carrier-grade NAT, a trusted Circuit Relay
v2 service may be required.

Operators may provide up to four explicitly trusted relay multiaddresses,
separated by semicolons, in `PER_PROVIDER_RELAY_PEERS`. Each address must end
in `/p2p/<peer-id>`. The node does not silently trust arbitrary public relays.
No relay is provisioned or paid for by this launcher.

## What startup proves

The startup log prints the PeerID and listening multiaddresses. A
`PER_LOCAL_NODE_DHT_READY` line means the node joined the public Amino DHT and
announced its synthetic public connectivity probe. If it only prints
`PER_LOCAL_NODE_DHT_PENDING`, local storage and the libp2p host may still be
running, but public DHT connectivity has not been established.

A successful DHT announcement does not by itself prove that another peer can
dial the laptop. Public reachability, relay use, Bitswap retrieval from a
second independent node, and PER entity recovery must be verified separately.

## Data and safety

- Do not delete `.per-node/identity.seed` or `.per-node/data/` while expecting
  the same node identity and local state.
- The identity seed and Cloudflare token are secrets; never publish them.
- This is a node process, not a system service. It stops when the process exits.
- No billing plan, paid service, firewall rule, or router configuration is
  changed automatically.
