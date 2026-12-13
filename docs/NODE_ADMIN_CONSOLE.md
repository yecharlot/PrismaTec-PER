# PER local node administration console

## Scope of v1

The runtime package exposes an authenticated, read-only HTTP handler through
`NewAdminHandler`. It serves a small dashboard at `/` and a JSON status
projection at `/api/v1/status`. It does not create, mutate, recover, or transfer
entities. All entity mutations remain exclusively behind `Entity.RequestTransition`.

The caller supplies an `AdminSnapshotFunc` assembled inside the node process.
That callback must return defensive snapshots and distinguish connected peers
from peers merely known to discovery. The handler intentionally does not open
Pebble, create a libp2p host, or own the node lifecycle.

## Security requirements

- Generate a token with `per.GenerateAdminToken()` and store it outside the
  repository with owner-only permissions.
- Supply the token in the HTTP `Authorization: Bearer` header.
- Bind the HTTP server to `127.0.0.1` by default. Do not bind to
  `0.0.0.0` or expose this administrative interface to the public Internet.
- The dashboard keeps the token only in the current page memory and asks again
  after reload.
- The handler permits GET only, disables caching, sets restrictive browser
  security headers, and does not enable CORS.
- For remote administration, use a separately secured private overlay/tunnel
  and an explicit deployment review; this handler alone is not a remote-access
  security boundary.

## Node composition

The application that owns the PER runtime must also own the HTTP server,
libp2p host, discovery service, and IPFSStore. Do not open the same Pebble
store from a second administrative process. Build the status callback from
the live Entity, the host's active network connections, and the discovery
table's known peers. Do not label discovered peers as connected.

This handler is the HTTP/UI boundary only. A production node executable and
its lifecycle wiring are a subsequent integration step; the interactive
`examples/lan-peer-validation` program remains a validation harness, not a
production daemon.

## API

`GET /` — authenticated dashboard.

`GET /api/v1/status` — authenticated JSON projection:

- `identity.root_cid`, `identity.node_id`, `identity.peer_id`
- `version`, `history_length`
- `connected_peers`, `known_peers`
- `root_cids` (optional)
- `observed_at`

All other methods receive HTTP 405. Invalid credentials receive HTTP 401.
Snapshot failures receive HTTP 503.
