# Native peer discovery and connectivity

PER does not require a public Kademlia network or a third-party discovery service.

## Discovery modes

- **LAN:** `NewPeerDiscovery(host)` starts libp2p mDNS using the PER-specific `_prismatec-per._udp` service. Discovered peers are recorded with their multiaddresses.
- **Internet / managed networks:** `NewStaticPeerDiscovery(host, peers...)` accepts explicitly configured peer IDs and multiaddresses. This supports public addresses, VPN/private overlays, port-forwarded nodes, and operator-managed relay addresses.
- **Transfer:** both modes implement PER's existing content-routing port. The adapter treats every known peer as a candidate; the existing authenticated libp2p stream protocol checks whether the peer has the requested block. Received bytes remain CID-verified before durable storage.

The adapter's `Provide` method does not publish provider records globally. This is intentional: mDNS and configured peer addresses are the discovery mechanisms, not a hidden DHT dependency.

## Internet reachability limits

Peer discovery and network reachability are separate concerns. A peer can be known but unreachable if it is behind restrictive NAT/firewall rules. Direct Internet connectivity therefore requires a reachable public multiaddress, suitable port forwarding, a VPN/private overlay, or a relay address configured by the network operator. Automatic NAT traversal and relay orchestration are not claimed by this phase.

## Ownership and security

- The caller owns and closes the libp2p host.
- `PeerDiscovery.Close()` stops only its mDNS service.
- Peer identity is authenticated by libp2p transport; entity manifests retain their Ed25519 signatures.
- Custody authorization remains enforced independently by `CustodyAuthorizer`.
- mDNS is local-network discovery, not an authorization mechanism. A discovered peer is still untrusted until its identity, manifest signature, and custody policy are checked.
