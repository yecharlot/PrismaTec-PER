# PER node control plane: dashboard, MCP and live LispAI/AOS evolution

## Scope

The Ubuntu node starts one private HTTP listener in the same Go/libp2p process:
- browser dashboard at `/`;
- authenticated management API under `/api/v1/`;
- MCP endpoint at `/mcp`, combining existing ARKEA tools with PER node-control tools.

The control plane does not create a second libp2p identity. It creates/recoveries one administrative PER Entity whose RootCID is deterministically derived from the persistent node identity seed. RootCID remains distinct from NodeID and PeerID. Its history, state and AOS definition blocks are persisted in the same PER content-addressed store.

## Security model

The VPS installer generates two independent 256-bit bearer tokens:
- `PER_ADMIN_TOKEN` for the dashboard/API;
- `PER_MCP_TOKEN` for MCP clients.

Both are stored in `$HOME/.local/share/prismatec-per/per-node.env` (mode 0600; installation root follows `PER_HOME` if overridden). Do not publish, paste, or send this file through chat. The node identity seed is in the same protected file; do not regenerate it if identity continuity is required.

The listener defaults to `127.0.0.1:8788`. The process rejects non-loopback bind addresses even if `PER_ADMIN_HTTP_ADDR` is overridden. It is not exposed by the VPS firewall. From the operator workstation:

```sh
ssh -N -L 8788:127.0.0.1:8788 <vps-user>@<vps-host>
```

Open `http://127.0.0.1:8788/` and enter the admin token. MCP clients use `http://127.0.0.1:8788/mcp` through the same tunnel and the separate MCP token. A public deployment must terminate HTTPS at a trusted reverse proxy, keep the application bound to loopback, and set `PER_ADMIN_ALLOWED_ORIGIN` to the exact browser origin.

MCP validates bearer credentials and the Origin header. This increment supports JSON request/response over HTTP POST; server-initiated streams and OAuth authorization discovery are not included. Use a private tunnel until those features are implemented.

## Dashboard and MCP capabilities

### Node and network
- Read PeerID, RootCID, control-entity version, active AOS definition CID, listen addresses, connected peers, DHT routing-table size, storage modes and uptime.
- List connected peers.
- Connect to a peer using a full libp2p multiaddress ending in `/p2p/<peer-id>`.
- Disconnect a selected peer.

### LispAI
- Evaluate LispAI against the current committed control-entity snapshot (dry-run).
- Stage an immutable, pinned source/evaluation artifact by CID.
- Commit typed LispAI proposals using `RequestTransition`, with actor authentication, authority/capability check, exact expected version, isolated draft, evidence and atomic record+outbox persistence.
- Read the control entity's current state and causal history length.

The evaluator remains bounded and pure: `recordar` / `borrar` produce proposals. The control plane applies only those typed proposals inside a PER transition; it does not evaluate shell commands, load native plugins or grant operating-system access.

### Explicit peer content transfer

- HTTP `POST /api/v1/blocks/{cid}/retrieve-from-peer` accepts `{peer_id}` and fetches that CID from the exact selected PER peer over `/prismatec-per/block-exchange/1.0.0`; it bypasses public Amino DHT provider discovery, rejects private blocks, verifies the CID and pins the result locally.
- MCP tool: `per.data.retrieve_from_peer` with `cid` and `peer_id`.
- Dashboard: Data Explorer exposes a separate explicit-peer retrieval action; public DHT retrieval remains a different operation.

### RootCID entity synchronization
- Inspect a locally persisted entity manifest by stable RootCID.
- Publish a locally stored entity's signed manifest and announce every block in its commit, record, outbox, cognition and AOS dependency DAG.
- Recover a complete remote entity through the existing `EntitySync` runtime: provider discovery, signed manifest verification, explicit custody authorization, CID-checked block transfer, causal/outbox/cognition/AOS validation, then atomic installation.
- HTTP routes: `GET /api/v1/entities/{rootCID}`, `POST /api/v1/entities/{rootCID}/provide` and `POST /api/v1/entities/{rootCID}/sync`.
- MCP tools: `per.entity.inspect`, `per.entity.provide` and `per.entity.sync`.
- Recovery fails closed unless the remote PeerID is explicitly authorized for that RootCID. `PER_PROVIDER_CUSTODY_ALLOWLIST` accepts `rootCID=peerID[,peerID];rootCID2=peerID`. An unset value allows publication but denies remote recovery.
- Publishing does not grant custody authority; provider discovery, manifest signature and custody authorization remain separate checks.
- Publication uses the public block-provider path. If any commit dependency is marked private, publication fails closed rather than announcing or serving that block. Private entity DAG transport is not part of this phase.

### LISPAI-AOS
- Compile and stage a manifest candidate by CID.
- Activate a definition using `RequestTransition` with capability `aos:define` and an exact expected version.
- The committed record links the version-bound AOS definition block, RootCID, predecessor definition and effective entity version.
- Read the currently committed AOS definition block and manifest.

AOS activation changes the declarative definition associated with the control entity. It does not execute arbitrary native code. Descriptive capabilities in an AOS manifest do not grant PER authority.

### MCP tool names

- `per.data.retrieve_from_peer`
- `per.entity.inspect`
- `per.entity.provide`
- `per.entity.sync`
- `per.node.status`
- `per.node.peers`
- `per.node.connect_peer`
- `per.node.disconnect_peer`
- `per.lispai.state`
- `per.lispai.evaluate`
- `per.lispai.stage`
- `per.lispai.commit`
- `per.aos.stage`
- `per.aos.activate`
- `per.aos.active`

The existing ARKEA reasoning, interpretation, hypothesis discovery and planning tools are also exposed.

## PER authority boundary

All persistent LispAI state changes and AOS definition activations pass through `RequestTransition`. MCP does not have a second commit route. A stale expected version is rejected; the caller must read the new version and re-evaluate/re-submit. Every successful commit adds causal evidence and persists record + outbox atomically.

The control actor is accepted only behind the dashboard or MCP bearer-authentication boundary. The administrative control entity is separate from application entities hosted or exchanged by the network node. It does not grant authority over arbitrary other RootCIDs.

## Remaining limits

This is a live administrative control plane, not arbitrary system execution. It does not yet:
- create or transfer custody for arbitrary application entities;
- dynamically load native Go plugins, execute shell commands, or modify the host OS;
- change storage backends, firewall rules, listener ports or systemd configuration in-place;
- implement role-scoped credentials, OAuth discovery, operator-action audit for non-entity network actions, or server-initiated MCP streams;
- display physical disk allocation or write amplification.

Network and storage configuration changes still require a planned service restart. Native extensions, if ever supported, must be declarative or sandboxed and must not bypass PER authority.

## Configuration

```ini
PER_ADMIN_HTTP_ADDR=127.0.0.1:8788
PER_ADMIN_TOKEN=<generated secret>
PER_MCP_TOKEN=<generated secret>
PER_ADMIN_ALLOWED_ORIGIN=
# Optional; leave empty to allow publication but deny remote entity recovery.
# Quote the complete value because semicolons are part of the list syntax.
PER_PROVIDER_CUSTODY_ALLOWLIST='rootCID=peerID[,peerID];rootCID2=peerID'
```

If both tokens are absent, the management listener remains disabled. If only one is present, node startup fails closed.
