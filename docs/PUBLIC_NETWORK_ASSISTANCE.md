# Public-network assistance for PER peers

The PER libp2p host can opt into network-assistance mechanisms without changing entity identity, custody authorization, persistence, or synchronization semantics. The `lan-peer-validation` example exposes the existing runtime options so operators can test them explicitly.

## Optional flags

The following flags are accepted by both `serve` and `sync`:

- `--autonat-v2`: enable libp2p AutoNAT v2 reachability assessment.
- `--hole-punching`: enable libp2p direct-connection hole punching. It is opportunistic and depends on both peers, their NAT behavior, and network conditions.
- `--nat-port-mapping`: request router-assisted port mapping where the router supports it (for example, UPnP or NAT-PMP).
- `--relay-peer <multiaddress>`: add a trusted Circuit Relay v2 peer. Repeat the flag to provide multiple independently operated relay candidates. The multiaddress must end in `/p2p/<RELAY_PEER_ID>`.

Example:

```sh
go run ./examples/lan-peer-validation serve \
  --discovery static \
  --store ./per-provider-data \
  --key ./per-provider.key \
  --root routed-validation-demo \
  --node provider-A \
  --listen /ip4/0.0.0.0/tcp/4001 \
  --autonat-v2 \
  --hole-punching \
  --nat-port-mapping \
  --relay-peer /dns4/relay.example.net/tcp/4001/p2p/<RELAY_PEER_ID>
```

The consumer can use the same network-assistance flags on its `sync` command. It must still pin the provider's exact PeerID with `--provider` and supply the provider's reachable address or relay circuit address through `--provider-addr` as appropriate.

## Relay trust and operation

PER does not bundle, provision, or automatically trust a public relay. Every relay address is supplied by the operator and must identify a Circuit Relay v2 service that the operator trusts. A relay candidate is not itself a custody authority; entity manifests, signatures, CID checks, and the consumer's custody allowlist remain authoritative.

A node behind restrictive NAT generally needs a relay reservation to remain reachable while direct hole punching is unavailable. Static relay candidates enable libp2p AutoRelay to attempt reservations and advertise relay addresses. A relay service must be operated and reachable independently. Multiple relay candidates are useful only when they represent genuinely independent operators and failure domains.

## What these flags do not guarantee

- AutoNAT v2 reports reachability; it does not make an unreachable node reachable by itself.
- Hole punching can fail with symmetric or restrictive NAT, carrier-grade NAT, firewall policy, or incompatible peer conditions.
- Port mapping works only when the local router supports and permits the mapping protocol.
- AutoRelay requires an available Circuit Relay v2 service and a successful reservation.
- This feature does not create a public relay network, a public DHT, or a TURN service.
- A successful loopback CI test is not proof of public Internet reachability.

The existing explicit-address path remains supported and is the deterministic fallback. See [ROUTED_NETWORK_FIELD_VALIDATION.md](ROUTED_NETWORK_FIELD_VALIDATION.md) for the two-network test procedure. Record whether the successful connection was direct, hole-punched, or relayed; do not report one path as another.


## Operator-announced public addresses

The production node accepts the optional environment variable
`PER_PROVIDER_ANNOUNCE_ADDRS`. It is a semicolon-separated list of public
multiaddresses, without a trailing `/p2p/<peer-id>`. Supported transport
forms must include TCP or QUIC v1, for example:

```sh
PER_PROVIDER_ANNOUNCE_ADDRS="/ip4/203.0.113.10/tcp/4001;/ip4/203.0.113.10/udp/4001/quic-v1"
```

A DNS name can be used when the public IP changes but the DNS record is kept
up to date:

```sh
PER_PROVIDER_ANNOUNCE_ADDRS="/dns4/per.example.net/tcp/4001;/dns4/per.example.net/udp/4001/quic-v1"
```

The node appends its own current PeerID to advertised addresses. Do not include
`/p2p/<peer-id>` in this setting. The value is validated at startup; malformed,
duplicate, or transport-less addresses prevent startup rather than silently
advertising a bad route. The configured addresses are added to libp2p's
discovered addresses; they do not suppress discovered or relay addresses.

For the VPS installer, edit the protected file
`~/.local/share/prismatec-per/per-node.env`, set
`PER_PROVIDER_ANNOUNCE_ADDRS`, then restart the node. The setting is optional;
an empty value leaves address advertisement to libp2p's discovery and network
assistance mechanisms. To change the advertised address later, edit the same
setting and restart. The persisted identity seed, PeerID, RootCID, and data
directory are not regenerated.

Important distinctions:

- `PER_PROVIDER_LISTEN_PORT` controls local TCP and QUIC listen sockets.
- `PER_PROVIDER_ANNOUNCE_ADDRS` controls extra addresses advertised to peers.
- A manually announced address is an operator assertion, not a reachability
  proof. It must route to this node and the corresponding TCP/UDP ports must
  be forwarded and allowed by host and provider firewalls.
- AutoNAT v2 assesses reachability; it does not reliably discover or guarantee
  a stable public IP. Hole punching and NAT port mapping remain opportunistic.
- If the public IP is dynamic, use a DNS name whose record is updated, or edit
  the environment value and restart when the IP changes.
- Admin/MCP remains bound to loopback by default and is not exposed by this
  setting.
