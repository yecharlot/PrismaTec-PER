# PER VPS node — static binary deployment

## Contract

The VPS installer does exactly two things: downloads a prebuilt Linux static executable for the VPS CPU architecture, verifies its SHA-256, and starts it in the background. It does not install Go or any package, clone source code, invoke APT, request sudo, create OS users, register system services, edit firewall rules, or modify files outside the invoking user's PER directory.

The release pipeline builds the executable in GitHub Actions for Linux amd64 and arm64 with `CGO_ENABLED=0`. The VPS needs no Go toolchain. The node uses Pebble for block and DHT persistence and includes the dashboard/MCP control plane already compiled into the executable.

## Install and run

Run as the normal VPS account, never with sudo:

```sh
curl -fL https://raw.githubusercontent.com/yecharlot/PrismaTec-PER/main/deploy/per-vps-install.sh -o per-vps-install.sh
chmod 700 per-vps-install.sh
./per-vps-install.sh
```

The installer requires pre-existing `curl`, `sha256sum`, `od`, and `nohup` utilities. If one is absent, it stops and names the missing utility; it does not install it. Supported CPU architectures are x86_64/amd64 and aarch64/arm64. The release asset is selected automatically.

Optional environment variables:

- `PER_LISTEN_PORT`: libp2p TCP + QUIC UDP port; default `4001`.
- `PER_HOME`: installation/data directory; default `$HOME/.local/share/prismatec-per`.
- `PER_RELEASE_TAG`: static binary release tag; default `vps-latest`.
- `PER_PROVIDER_CUSTODY_ALLOWLIST`: optional RootCID-scoped custodian policy, configured in `per-node.env` after installation. Syntax: `rootCID=peerID[,peerID];rootCID2=peerID`. Quote the complete value in the shell env file. If empty, the node can publish locally stored entities but rejects remote entity recovery.

## Files and process

Everything is stored under `$HOME/.local/share/prismatec-per` (or `PER_HOME`):

- `bin/per-node`: verified static executable.
- `data/`: Pebble block and DHT stores.
- `per-node.env`: persistent identity, admin token and MCP token; mode 0600.
- `logs/per-node.log`: node log.
- `per-node.pid`: background process PID.

The installer refuses to overwrite an existing PER directory or identity. Preserve both `per-node.env` and `data/` to retain the node's identity and state. Do not publish or paste the configuration file: it contains the identity seed and bearer credentials.

The process is launched with `nohup` and continues after the SSH session closes. This is a background process, not a systemd-managed service; it will not automatically restart after a VPS reboot or process crash.

Check status and logs:

```sh
PID_FILE="$HOME/.local/share/prismatec-per/per-node.pid"
kill -0 "$(cat "$PID_FILE")" && echo "PER process is running"
tail -f "$HOME/.local/share/prismatec-per/logs/per-node.log"
```

Stop it:

```sh
kill "$(cat "$HOME/.local/share/prismatec-per/per-node.pid")"
```

## Dashboard and MCP

The dashboard binds to `127.0.0.1:8788`; MCP is at `127.0.0.1:8788/mcp`. Keep this port private. From the operator workstation:

```sh
ssh -N -L 8788:127.0.0.1:8788 <vps-user>@<vps-host>
```

Open `http://127.0.0.1:8788/`. The admin and MCP bearer tokens are separate and stored in `per-node.env`. The panel exposes the existing PER node controls and ARKEA MCP tools; it does not grant shell or OS administration. The RootCID entity section can inspect and publish a locally persisted entity, or recover its complete DAG from an authorized custodian. Recovery authorization is configured per RootCID using `PER_PROVIDER_CUSTODY_ALLOWLIST`; the default empty policy is fail-closed.

## Network and validation boundary

For inbound peer connectivity, configure TCP and UDP `4001` (or the selected port) in the VPS provider's external security group. The installer does not touch host or provider firewall settings. A `PER_LOCAL_NODE_DHT_READY` log proves DHT bootstrap/provider announcement, not end-to-end WAN retrieval; verify with a second physical node on another network.

This is a first VPS node pilot, not a hardened cluster. It does not provide consensus, relay fleet, automatic process supervision, public dashboard TLS, failover, or block garbage collection.
