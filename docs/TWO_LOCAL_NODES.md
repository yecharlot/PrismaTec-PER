# Verify transfer between two local PER nodes

This test uses two independent libp2p processes on one laptop:

- Node A is the already-running `per-local-ipfs-node`, with its existing
  persistent identity and Pebble data.
- Node B is a fresh verifier process with a separate identity and separate
  Pebble stores under `.per-node-verifier/data/`.

Node B first confirms that it does not have the requested CID, discovers
Node A as a provider through the public Amino DHT, dials Node A using its
explicit local multiaddress, retrieves the block with PER's native Bitswap
1.2.0 engine, verifies the CID, and persists the verified bytes locally.

## Run

Keep Node A running in its existing terminal. Open a second terminal in the
same repository checkout and run:

```sh
chmod +x scripts/verify-two-local-per-nodes.sh
./scripts/verify-two-local-per-nodes.sh \
  bafkreige7ocvernnbx2nkzeikcrw7hnslqrcjvqhm5xj6ixzv6mbwe3nqm \
  /ip4/127.0.0.1/tcp/34551/p2p/12D3KooWRs6Gzj6Eyxnc7UNRn2k2fP4wWv17uSDkM2EK3DqN4UeJ
```

Use the exact TCP multiaddress printed by Node A if its port differs. The
verifier requires a fresh data directory; delete only
`.per-node-verifier/data/` before a repeated clean test, never Node A's
`.per-node/` directory or identity seed.

## Success criteria

A successful run ends with `PER_VERIFY_SUCCESS` and includes all of:

- `PER_VERIFY_LOCAL_COPY=ABSENT`
- `PER_VERIFY_DHT_PROVIDER_FOUND` for Node A's PeerID
- `PER_VERIFY_PEER_CONNECTED`
- `PER_VERIFY_BITSWAP_RECEIVED`
- `PER_VERIFY_SUCCESS` with the expected CID

This proves one-way public Amino provider discovery and Bitswap block transfer
between two independent processes on the same laptop. It does not yet prove
cross-network reachability, relay behavior, multi-node entity recovery, or
Cloudflare-backed storage. The test does not modify or stop Node A.
