# Deploy a PER node on an Ubuntu VPS

## Scope

This deploys the existing Go/libp2p node as a persistent systemd service. It builds from the selected repository ref, stores entity blocks and DHT records in local Pebble, and uses one fixed TCP + QUIC port. It does not deploy Cloudflare, a relay, consensus, or a production cluster. When management tokens are provisioned, it also starts a private dashboard and MCP HTTP endpoint on loopback.

The installer supports Ubuntu 22.04/24.04 LTS on x86_64 and ARM64. Other Ubuntu releases are best-effort. It downloads Go 1.26.12 from go.dev and verifies the official SHA-256 for the selected architecture before installation.

## Install

Download `deploy/per-vps-install.sh` from the repository and inspect it before execution. Then:

```sh
chmod 700 per-vps-install.sh
sudo bash ./per-vps-install.sh
```

Before installing, the script refreshes APT package indexes. If that refresh reports errors from unrelated third-party repositories, it checks that cached package candidates are available for every required Ubuntu package. It checks candidates with `LC_ALL=C` so localized Ubuntu output cannot break the check. It proceeds only when those candidates exist; otherwise it stops with the missing package names and asks for the APT source to be repaired. It never disables, edits, or trusts an unsigned repository, and never changes the host's APT source configuration.

Optional settings can be supplied before running:

```sh
sudo env PER_LISTEN_PORT=4001 PER_GIT_REF=main bash ./per-vps-install.sh
```

The script:
- installs required OS packages and a checksum-verified Go toolchain;
- clones the selected PER ref and records its exact source commit;
- compiles `cmd/per-local-ipfs-node`;
- creates a dedicated unprivileged `per` service account;
- generates one persistent Ed25519 seed and protects it in `/etc/per/per-node.env`;
- configures Pebble for both entity and DHT storage (no Cloudflare quota use);
- configures a fixed TCP + QUIC port (default 4001);
- installs and starts `per-node.service`;
- opens the port in UFW only if UFW is already active.

It deliberately refuses to overwrite an existing installation. It does not enable UFW, alter SSH rules, change cloud billing, or provision paid services.

## VPS firewall

In the VPS provider's network firewall/security group, allow inbound:
- TCP 4001
- UDP 4001 (QUIC)

If a different port was selected, use that port. The installer opens UFW rules only when UFW is already active. Do not expose unrelated ports. The dashboard/MCP listener is bound to loopback and must not be opened directly to the Internet.

## Verify

```sh
sudo systemctl status per-node --no-pager
sudo journalctl -u per-node -n 100 --no-pager
sudo journalctl -u per-node -f
```

Look for:
- `PER_LOCAL_NODE_START` — process started;
- `PER_LOCAL_NODE_ADDRESS` — actual listening multiaddresses;
- `PER_LOCAL_NODE_DHT_READY` — joined public Amino DHT and announced its synthetic probe.

A DHT-ready log does not prove inbound WAN connectivity or successful Bitswap transfer from another physical machine. Those require a second node on another network and an explicit provider-discovery + block-retrieval test.

## Dashboard and MCP

The dashboard is available on the VPS at `http://127.0.0.1:8788/`; the MCP endpoint is `http://127.0.0.1:8788/mcp`. Both are private. From the operator workstation, create an SSH tunnel:

```sh
ssh -N -L 8788:127.0.0.1:8788 <vps-user>@<vps-host>
```

Open `http://127.0.0.1:8788/` and enter the admin bearer token. MCP clients use the separate MCP bearer token. The tokens are stored in `/etc/per/per-node.env`; never share that file. The browser stores its admin token only in the current tab's session storage.

The panel displays PeerID, RootCID, control-entity version, active AOS definition, addresses, peers, DHT routing size, storage mode and uptime. It can connect/disconnect peers, evaluate LispAI, stage immutable candidates, and commit LispAI state proposals through RequestTransition. It can also compile, stage and activate LISPAI-AOS definitions through a versioned PER transition. MCP exposes the same controls plus the existing ARKEA reasoning tools. Detailed boundaries: [PER node control plane](PER_NODE_CONTROL_PLANE.md).

**Important:** LispAI evaluation returns proposals only; the explicit commit operation applies them through the node's administrative PER Entity and RequestTransition. AOS activation likewise attaches a version-bound definition block to a committed entity record. These operations do not execute arbitrary native code, grant OS privileges, or mutate unrelated application entities. Storage backend, firewall, listener and systemd changes still require a planned restart. The admin service remains loopback-only; use the SSH tunnel above rather than exposing port 8788.

## Identity, data, and operations

- Persistent identity/config: `/etc/per/per-node.env` (root:per, mode 0640).
- Pebble data: `/var/lib/per/data`.
- Binary/source: `/opt/prismatec-per/`.
- Build record: `/opt/prismatec-per/BUILD-INFO`.

Back up the identity seed securely and separately from the data directory. Never paste it into chat, GitHub, a public Gist, or a ticket. Do not regenerate it when the node's PeerID must remain stable. Back up the data directory only after stopping the service cleanly.

Stop/start/restart:

```sh
sudo systemctl stop per-node
sudo systemctl start per-node
sudo systemctl restart per-node
```

For a clean backup, stop the service, copy both the identity configuration and data directory to protected storage, then start the service again. Do not copy an actively changing Pebble directory as if it were a consistent backup.

## Current production-readiness boundary

This is a first VPS node / network pilot, not a fully hardened production cluster. Before treating it as production infrastructure, validate:
1. inbound connectivity from a second physical host on a different network;
2. provider discovery and Bitswap block retrieval across WAN;
3. identity + Pebble backup/restore on a clean replacement VPS;
4. long-running service restart and disk-growth behavior;
5. resource sizing and monitoring for the actual VPS.

No consensus, relay fleet, block garbage collection, automatic mirror reconciliation, public TLS management endpoint, OAuth authorization discovery, arbitrary native-code hot loading, or multi-node failover is provided by this installer.
