# PER node with local administration console (Android / Andronix)

This package is a single-process Linux node executable. It owns the PER Pebble/IPFS
store, libp2p host, mDNS discovery, entity recovery, and local HTTP administration
server. The administration server does not open a second store or process.

## Build artifact

GitHub Actions builds `cmd/per-node` for Linux ARM64 using Go 1.26.x,
`CGO_ENABLED=0`, and `GOOS=linux GOARCH=arm64`. The workflow verifies the
AArch64 ELF header and rejects a dynamic ELF interpreter. It uploads:

- `per-node-admin-linux-arm64`
- `SHA256SUMS`

The artifact is retained for 30 days and is not committed to Git.

## Run on Andronix

Extract the artifact and run:

```sh
chmod +x per-node-admin-linux-arm64
sha256sum -c SHA256SUMS
./per-node-admin-linux-arm64 \
  --root <stable-root-label> \
  --node android-node-1 \
  --store "$HOME/.local/share/per-node/data" \
  --key "$HOME/.local/share/per-node/node.key" \
  --admin-listen 127.0.0.1:8788 \
  --admin-token-file "$HOME/.config/per-node/admin.token"
```

Open `http://127.0.0.1:8788/` in the Android browser on the same device.
Read the bearer token from the file printed as `ADMIN_TOKEN_FILE`:

```sh
cat "$HOME/.config/per-node/admin.token"
```

Paste it into the dashboard. The token file is created with mode 0600. Keep it
private. The P2P listener is separate from the admin listener.

## Security and scope

- The admin listener accepts only a loopback IP address and rejects wildcard or
  LAN/public bind addresses. Do not expose the admin UI through a reverse proxy.
- The dashboard shell is public only on loopback; `/api/v1/status` requires the
  bearer token and is read-only.
- There is no HTTP mutation, custody transfer, or remote shell endpoint.
- The node initializes a new RootCID with a genesis transition and recovers an
  existing manifest on restart. It announces the entity through the existing
  mDNS discovery path.
- The node currently starts one entity per process and reports its own RootCID.
  This is an initial operational node, not a multi-tenant node manager.
- The local owner authenticator in this executable is only used by the internal
  genesis initialization path. No public transition endpoint is provided.
- mDNS discovery is LAN discovery. This does not guarantee Internet reachability,
  NAT traversal, or relay availability.
- A successful static cross-build does not prove compatibility with every
  Android kernel/PRoot configuration. Actual Andronix startup and a second-device
  connection must still be tested on the devices.

## Runtime ownership

The process is the sole owner of the Pebble-backed IPFSStore and libp2p host.
Do not start another PER process against the same store directory.
