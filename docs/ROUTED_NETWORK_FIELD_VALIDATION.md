# Routed-network peer validation

This procedure validates PER's explicit-peer path across two routed networks or two sites joined by a private VPN/overlay. It does not use mDNS, a public DHT, or automatic NAT traversal.

## Preconditions

- Use the same PER commit on both machines.
- Each machine has its own persistent Pebble directory.
- The provider has a stable libp2p key file and a stable PeerID.
- The provider is reachable from the consumer at a direct TCP multiaddress, either through a private VPN/overlay address or a deliberately configured public address and firewall/port-forward rule.
- The consumer knows the provider PeerID independently and will pin it in the custody allowlist.
- The sample `ownerAuthenticator` is a demonstration adapter, not production user authentication. Do not expose this probe as a production service.

Prefer a VPN/private overlay for the first test. If using a public address, expose only the required libp2p TCP port and restrict its source addresses where possible. Do not expose Pebble data directories or private key files.

## 1. Start the provider

On machine A, start the provider with static discovery. Static discovery on the provider does not require a peer list; it simply disables mDNS because this node is reached through an address configured by the consumer.

```sh
go run ./examples/lan-peer-validation serve \
  --discovery static \
  --store ./per-provider-data \
  --key ./per-provider.key \
  --root routed-validation-demo \
  --node provider-A \
  --listen /ip4/0.0.0.0/tcp/4001
```

Record `ROOTCID`, `PEERID`, and the reachable address. The provider's printed multiaddresses may contain local or wildcard addresses that are not reachable from the other site. Use the actual VPN IP, public IP, or DNS name that the consumer can route to, while retaining the provider's listening port and exact PeerID.

The consumer address must be a complete libp2p multiaddress ending in `/p2p/<PROVIDER_PEER_ID>`, for example:

```text
/ip4/<VPN_OR_PUBLIC_IP>/tcp/4001/p2p/<PROVIDER_PEER_ID>
```

Replace both placeholders with real values; do not type the angle brackets literally. A DNS address can use `/dns4/<HOSTNAME>/tcp/4001/p2p/<PROVIDER_PEER_ID>`.

## 2. Synchronize from the consumer

On machine B, use the same RootCID label, exact provider PeerID, and reachable multiaddress:

```sh
go run ./examples/lan-peer-validation sync \
  --discovery static \
  --store ./per-consumer-data \
  --root routed-validation-demo \
  --provider <PROVIDER_PEER_ID> \
  --provider-addr /ip4/<VPN_OR_PUBLIC_IP>/tcp/4001/p2p/<PROVIDER_PEER_ID> \
  --node consumer-B \
  --listen /ip4/0.0.0.0/tcp/4002
```

The example rejects an address whose embedded PeerID differs from `--provider`. The latter is also passed to `NewPeerIDAllowlist`; knowing a reachable address does not grant custody authority.

Expected first synchronization:

- `SYNC_OK=true`
- `VERSION=1`
- `COUNTER=1`
- `HISTORY=1`

## 3. Test catch-up and provider restart

Stop the consumer. On the provider, enter:

```text
advance 2
advance 3
status
```

Run the consumer sync command again with the same consumer store. It should recover version 3 and history 3. Then restart the provider with the same Pebble directory and key file; its PeerID must remain unchanged, and the consumer must still synchronize version 3.

## 4. Diagnose failures by layer

- **Dial timeout / connection refused:** check routing, VPN membership, firewall rules, port forwarding, listen address, and whether the advertised IP is actually reachable. Peer discovery configuration cannot repair a blocked network path.
- **Peer ID mismatch:** the multiaddress suffix and `--provider` value do not identify the same libp2p key. Stop and verify the provider identity; do not bypass the check.
- **Custody unauthorized:** the consumer is not authorizing that PeerID. Correct the trust configuration explicitly; do not treat successful dialing as authorization.
- **Manifest or block verification failure:** preserve logs and investigate the signed manifest, CID, and history validation. Do not disable integrity checks.
- **No automatic route through restrictive NAT:** this procedure requires a reachable direct address. A later relay/NAT-traversal phase would need its own transport configuration and field tests.

## Record the result

Record the PER commit SHA, both operating systems, VPN/provider network, consumer-visible multiaddress, provider PeerID before and after restart, sync outputs, firewall rules, and relevant logs. A loopback CI pass is not a routed-network field pass.

## Scope

This test exercises explicit static peer configuration and direct reachable libp2p transport. It does not validate automatic NAT traversal, relay reservation/operation, arbitrary public Internet reachability, multi-provider failover, or consensus. It does not require or depend on a public Kademlia network.
