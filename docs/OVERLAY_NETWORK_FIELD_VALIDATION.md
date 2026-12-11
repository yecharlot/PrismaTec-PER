# Routed-network field validation over a private overlay

This procedure validates PER synchronization between two independently connected machines without renting or operating a VPS. It uses a private overlay network (for example, Tailscale or an operator-managed WireGuard network) to provide a reachable address. The overlay is a transport path, not a PER authority or storage service.

This is a real two-machine network test, not a loopback test. It does **not** prove arbitrary public-Internet reachability or PER-native automatic NAT traversal. If the overlay uses a relay, record that fact: the test then validates PER over the overlay's relayed TCP path, not a direct peer-to-peer path.

## Preconditions

- Two machines in different physical networks (for example, home Wi-Fi and a mobile hotspot or another site).
- The same PER commit checked out on both machines.
- A private overlay joining both machines. No public VPS is required; use an existing overlay or a WireGuard endpoint already operated by the participants.
- The provider's overlay IP and TCP port 4001 reachable from the consumer.
- The provider's persistent key file and Pebble directory kept on the provider machine.
- The consumer independently pins the provider PeerID through the example's custody allowlist.
- Do not expose Pebble directories, private keys, or the example service to the public Internet.

The example's `ownerAuthenticator` is a demonstration adapter, not production user authentication. Do not expose this probe as a production service.

## 1. Join both machines to the private overlay

Connect both machines to the same private overlay and verify they can reach one another using the overlay's own diagnostic tool.

For Tailscale, for example:

```sh
tailscale status
tailscale ip -4
tailscale ping <PROVIDER_OVERLAY_IP>
```

Record whether the overlay reports a direct connection or a DERP/relay path. With WireGuard, record the peer's configured tunnel address and the latest handshake.

Allow inbound TCP 4001 on the provider from the consumer's overlay address/interface only. Do not open this port on the public interface.

## 2. Start the PER provider

On machine A, use a stable key and persistent store. Bind the libp2p listener to all interfaces so the overlay interface can receive traffic:

```sh
go run ./examples/lan-peer-validation serve \\
  --discovery static \\
  --store ./per-provider-data \\
  --key ./per-provider.key \\
  --root overlay-validation-demo \\
  --node provider-A \\
  --listen /ip4/0.0.0.0/tcp/4001
```

Record the printed `ROOTCID`, `PEERID`, and version. Do not use the wildcard address printed by the listener as the consumer's destination.

## 3. Synchronize from the second network

On machine B, substitute the provider's actual overlay IP and exact PeerID:

```sh
go run ./examples/lan-peer-validation sync \\
  --discovery static \\
  --store ./per-consumer-data \\
  --root overlay-validation-demo \\
  --provider <PROVIDER_PEER_ID> \\
  --provider-addr /ip4/<PROVIDER_OVERLAY_IP>/tcp/4001/p2p/<PROVIDER_PEER_ID> \\
  --node consumer-B \\
  --listen /ip4/0.0.0.0/tcp/4002
```

Expected first synchronization:

- `SYNC_OK=true`
- `VERSION=1`
- `COUNTER=1`
- `HISTORY=1`

The example rejects a multiaddress whose embedded PeerID differs from `--provider`. A reachable address does not grant custody authority.

## 4. Verify catch-up after disconnection

Stop the consumer process. In the provider terminal, enter:

```text
advance 2
advance 3
status
```

Restart the consumer with the same command and same `per-consumer-data` directory. Expected result:

- `SYNC_OK=true`
- `VERSION=3`
- `COUNTER=3`
- `HISTORY=3`

This verifies recovery from the provider's retained entity DAG rather than dependence on GossipSub event delivery.

## 5. Verify provider restart and identity continuity

On the provider, enter `quit`. Restart it with the exact same command, Pebble directory, and key file.

Verify:

- Provider PeerID is unchanged.
- Provider reports version 3.
- A subsequent consumer synchronization still recovers version 3 and history 3.

A regenerated key is a different transport identity and invalidates this continuity check.

## 6. Record evidence

Record the following in the test report:

| Field | Evidence |
|---|---|
| PER commit SHA | Exact commit on both machines |
| Date/time and timezone | Test timestamp |
| Machine A / B | OS and network type |
| Overlay | Tailscale, WireGuard, or other |
| Overlay path | Direct or relayed; diagnostic output |
| Provider overlay IP | Consumer-reachable address |
| Provider PeerID | Before and after restart |
| Firewall | Rule allowing only overlay TCP 4001 |
| Initial sync | Full command output |
| Catch-up sync | Full command output |
| Restart sync | Full command output |
| Logs | Connection, manifest, CID, and recovery errors |

A pass requires all three synchronization stages (initial, catch-up, and provider-restart recovery) on separate machines. Preserve logs; do not disable signature, CID, or custody checks to make a test pass.

## Scope and interpretation

A successful result proves that the tested PER commit can synchronize and recover an entity between these two machines over the recorded overlay path. It does not prove:

- arbitrary public Internet reachability;
- PER-native automatic NAT traversal or relay reservation/orchestration;
- resilience when every reachable custodian is unavailable;
- multi-provider quorum, consensus, or automatic fork resolution;
- long-duration retention or disaster recovery from an independently stored backup.

If the overlay reports a relay path, the result is still useful: it proves PER's application protocol works over that overlay relay path. It must not be reported as a direct TCP connection or as native PER relay support.
