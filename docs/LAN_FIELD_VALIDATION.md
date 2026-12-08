# LAN field validation

This procedure exercises PER over a real local network using two independent processes on two physical machines. It is not a substitute for the loopback integration tests; it validates multicast discovery, reachable TCP transport, signed manifest exchange, block transfer, and durable recovery on separate datastores.

**Use the same checked-out commit on both machines.** Record that commit SHA with the field report so results can be reproduced.

## Scope and limits

- This example tests **one LAN** with mDNS discovery. It does not test routed networks, public Internet, NAT traversal, VPN, or relay operation.
- Each machine owns its own Pebble store. Never point two processes at the same store directory.
- The provider's libp2p private key is persisted in a local file so its PeerID survives process restarts.
- The consumer explicitly authorizes the provider PeerID. mDNS discovery alone never grants custody authority.
- The example's `ownerAuthenticator` is a demonstration adapter, not production user authentication. Do not expose this probe as a production service.

## Network prerequisites

Use two machines connected to the same LAN and the same multicast domain/VLAN.

- Permit mDNS multicast traffic (UDP 5353) between the machines.
- Permit the provider's configured libp2p TCP listen port (default 4001) from the consumer machine.
- Permit the consumer's own listen port (default 4002) if local firewall policy requires it.
- Disable client isolation/AP isolation for the test SSID, or use a wired LAN.
- Do not expose these ports to the public Internet for this test.

If the network blocks multicast, mDNS discovery will not work even if direct TCP connectivity is possible. That is a network-policy failure to diagnose, not evidence that the peer's identity or entity data is invalid.

## 1. Start the provider

On machine A, clone the repository at the revision under test and run:

```sh
go run ./examples/lan-peer-validation serve \\
  --store ./per-provider-data \\
  --key ./per-provider.key \\
  --root lan-validation-demo \\
  --node provider-A \\
  --listen /ip4/0.0.0.0/tcp/4001
```

Record the printed `ROOTCID` and `PEERID`. The provider creates version 1 on first start, publishes its entity, and remains running. Its `PEERID` must remain the same after a restart using the same key file.

## 2. Synchronize from the consumer

On machine B, run the command with the exact RootCID and PeerID printed by machine A:

```sh
go run ./examples/lan-peer-validation sync \\
  --store ./per-consumer-data \\
  --root lan-validation-demo \\
  --provider <PROVIDER_PEER_ID> \\
  --node consumer-B \\
  --listen /ip4/0.0.0.0/tcp/4002
```

Expected first synchronization:

- `SYNC_OK=true`
- `VERSION=1`
- `COUNTER=1`
- `HISTORY=1`

The command exits after synchronization. The consumer store remains on disk.

## 3. Test offline catch-up

Leave the consumer stopped. In the provider terminal, enter:

```text
advance 2
advance 3
status
```

The provider should report version 3 and counter 3. Run the consumer command again with the same consumer store directory. Expected result:

- `SYNC_OK=true`
- `VERSION=3`
- `COUNTER=3`
- `HISTORY=3`

This checks that the consumer can recover missed versions from the authoritative commit DAG without relying on GossipSub event delivery.

## 4. Test provider process restart

In the provider terminal, enter `quit`. Start the exact same provider command again, retaining both `per-provider-data` and `per-provider.key`.

Check that:
- The printed PeerID is unchanged.
- The provider reports version 3.
- A subsequent consumer sync still reports version 3 and history 3.

Do not delete or regenerate the provider key during this check. A new key means a new transport identity and should not be treated as the same provider.

## Record the result

For a useful field report, record:

| Item | Value |
|---|---|
| Date/time and timezone | |
| PER commit SHA | |
| Machine A OS / network interface | |
| Machine B OS / network interface | |
| LAN type (wired / Wi-Fi) and VLAN | |
| Provider PeerID before/after restart | |
| Provider multiaddress | |
| Consumer synchronization output | |
| Provider restart result | |
| Firewall / multicast exceptions | |
| Failures and relevant logs | |

A passing result requires all four stages to succeed on separate machines. A loopback CI pass must not be recorded as a LAN field pass.

## Next network scope

For nodes on different routed networks, mDNS is not the discovery mechanism. Use explicitly configured reachable multiaddresses, a private VPN/overlay, port forwarding, or an operator-managed relay. This LAN probe intentionally does not claim to validate those paths; they need a separate test scenario.
