# libp2p CID Block Exchange

## Purpose

This layer connects PER's durable local CID block store to libp2p peers. It uses the libp2p `routing.ContentRouting` contract as an adapter boundary. PER can use its own `PeerDiscovery` implementation (LAN mDNS or configured static peers) or an optional Kademlia DHT; no public DHT is required.

## Components

- `PeerBlockExchange` receives an existing `host.Host`, the local `IPFSStore`, and a `routing.ContentRouting` implementation.
- `ProvideBlock` verifies that the local block exists and matches its CID before notifying the routing adapter. A DHT may publish a provider record; native `PeerDiscovery` does not publish global records.
- `FetchBlock` discovers providers, opens the PER block-exchange stream, receives the bytes, recomputes CIDv1/raw/SHA-256, and persists the block only after verification.
- `Replicate` implements the current `Replicator` port by storing and announcing the immutable record block.

The stream protocol is versioned as `/prismatec-per/block-exchange/1.0.0`. It uses bounded length-prefixed messages, a 32 MiB maximum block size, and a 30-second stream deadline. Provider data is treated as untrusted until the requested CID has been recomputed and matched.

## Composition

The application owns the libp2p host and selected discovery service. For a LAN, create `per.NewPeerDiscovery(host)`; for Internet or managed networks, create `per.NewStaticPeerDiscovery(host, peer.AddrInfo{...})`. Either can be passed as the `routing.ContentRouting` adapter. A Kademlia DHT remains optional.

```go
discovery, err := per.NewPeerDiscovery(libp2pHost) // LAN
if err != nil {
    return err
}
defer discovery.Close()

exchange, err := per.NewPeerBlockExchange(ipfsStore, libp2pHost, discovery)
if err != nil {
    return err
}
dispatcher, err := per.NewOutboxDispatcher(ipfsStore, exchange)
if err != nil {
    return err
}
```

The host and discovery-service lifecycle remain controlled by the application. Static peer addresses must be reachable; discovery alone does not bypass NAT or firewalls.

## Guarantees and limits

- CID verification happens before a fetched block is written to the local store.
- Missing providers, failed connections, malformed frames, oversized blocks, and CID mismatches are rejected.
- The adapter does not provide consensus, leader election, conflict resolution, or exactly-once delivery.
- The current `Replicator.Replicate(Record)` contract announces the record block only. It does not yet publish a complete entity commit DAG, RootCID head manifest, or automatic history synchronization. Those require a separate root-manifest and DAG-sync protocol.
- Native `PeerDiscovery` searches the known LAN/static peers. Kademlia is optional and, when selected, must be bootstrapped by the host application.
- The stream currently serves public CID-addressed blocks. Authorization and private-block encryption belong above this transport layer and must be designed before exposing confidential records to untrusted peers.

## Validation

The integration test creates two independent libp2p hosts and two independent Pebble-backed IPFS stores. It transfers a block through the stream handler, verifies the CID, and confirms that the receiver persisted the verified bytes. Provider discovery is supplied by configured peer addresses in the no-DHT integration test. A separate LAN mDNS test runs when multicast is available and skips when the test environment blocks it. Internet NAT traversal and relay orchestration are outside this phase.
