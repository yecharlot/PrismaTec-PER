# PER node control plane: dashboard, MCP and LispAI

## Scope of this increment

The Ubuntu node can optionally start one private HTTP listener that serves:
- a browser dashboard at `/`;
- authenticated JSON management endpoints under `/api/v1/`;
- an MCP Streamable HTTP endpoint at `/mcp`, which combines the existing ARKEA MCP tools with node-management and LispAI tools.

The dashboard and MCP listener share the same process as the libp2p node. They do not create a second node identity, datastore, or authority domain.

## Security model

The VPS installer generates two independent 256-bit random bearer tokens:
- `PER_ADMIN_TOKEN` for the dashboard/API;
- `PER_MCP_TOKEN` for MCP clients.

Both are stored in `/etc/per/per-node.env` (root:per, mode 0640). Do not publish, paste, or send this file through chat. Rotate credentials by a planned configuration change and service restart; do not regenerate the node identity seed.

The listener defaults to `127.0.0.1:8788`. It is not exposed by the VPS firewall. For remote browser access, create an SSH tunnel from the operator workstation:

```sh
ssh -N -L 8788:127.0.0.1:8788 <vps-user>@<vps-host>
```

Then open `http://127.0.0.1:8788/`. The browser asks for the admin token. For a remote MCP client, use `http://127.0.0.1:8788/mcp` through the same tunnel and configure the separate MCP bearer token. A public deployment must terminate HTTPS at a trusted reverse proxy and set `PER_ADMIN_ALLOWED_ORIGIN` to the exact browser origin; do not bind this management service to `0.0.0.0` on an untrusted network.

MCP requests validate bearer credentials and the Origin header. The implementation uses the JSON-RPC request/response path over HTTP POST; server-initiated streaming and OAuth authorization discovery are not included in this increment. Use a private tunnel until those features are implemented.

## Available operations

### Dashboard and HTTP API

- View PeerID, listen addresses, connected-peer count, DHT routing-table size, storage modes and uptime.
- List connected peers and disconnect a selected peer.
- Evaluate LispAI in dry-run mode.
- Store and pin an immutable LispAI source/evaluation candidate by CID.
- Compile a LISPAI-AOS source against an explicitly supplied RootCID and store/pin the compiled manifest candidate by CID.

### MCP tools

The endpoint merges the existing ARKEA tools with:
- `per.node.status`
- `per.node.peers`
- `per.node.disconnect_peer`
- `per.lispai.evaluate`
- `per.lispai.stage`
- `per.aos.stage`

ARKEA reasoning and interpretation tools remain available through the existing ARKEA MCP server.

## LispAI execution and PER authority

LispAI is executed through the existing bounded parser/evaluator. The evaluator is pure with respect to the host and entity: forms such as `recordar` and `borrar` return typed proposals; they do not write directly to the PER entity. Evaluation has parser and execution budgets.

Staging stores a content-addressed, pinned artifact containing the source and dry-run result. Staging is not activation. AOS staging compiles and stores a manifest candidate; it is not an AOSDefinitionBlock attached to a committed entity version.

This distinction is deliberate. The current public-network node process owns a libp2p host, DHT router and IPFS block store; it does not recover and own a configured PER Entity with an authenticated actor, capability set, expected version, transition invariants and atomic persistence path. Therefore this increment does **not** claim arbitrary hot code activation or direct entity mutation. Activating a LispAI/AOS extension must be added as a versioned PER transition through `RequestTransition`, with authentication, authorization, reviewable evidence and rollback by a later transition. No MCP or web operation may bypass that path.

## Current limitations and next implementation steps

This is an initial management plane, not yet complete node administration. It does not yet:
- create/recover arbitrary PER entities or transfer custody;
- activate LispAI/AOS code at runtime;
- dynamically load native Go plugins, execute shell commands, or modify systemd/network configuration;
- change storage backends, firewall rules, listener ports or identity in-place;
- provide role-scoped credentials, OAuth discovery, audit ledger for operator actions, or server-initiated MCP streams;
- display physical disk allocation or write amplification.

The next safe step is to give the node a persistent, explicitly configured administrative PER Entity and bind each management action to a capability + expected version. LispAI/AOS modules can then be proposed, compiled, tested, approved and committed as entity evolution. Runtime extension points should be declarative and sandboxed; arbitrary host-code execution is not an acceptable substitute for PER authority.

## Configuration

```ini
PER_ADMIN_HTTP_ADDR=127.0.0.1:8788
PER_ADMIN_TOKEN=<generated secret>
PER_MCP_TOKEN=<generated secret>
PER_ADMIN_ALLOWED_ORIGIN=
```

If both tokens are absent, the management listener remains disabled. If only one is present, node startup fails closed.
