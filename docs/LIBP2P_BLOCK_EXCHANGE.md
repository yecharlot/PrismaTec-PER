# libp2p CID Block Exchange

## Purpose

This layer connects PER's durable local CID block store to the libp2p peer network. It uses the libp2p `routing.ContentRouting` contract for provider announcements and discovery. A Kademlia DHT instance implements that contract and is supplied by the owning node runtime; PER does not create a second host or a parallel DHT.

## Components

- `PeerBlockExchange` receives an existing `host.Host`, the local `IPFSStore`, and a `routing.ContentRouting` implementation.
- `ProvideBlock` verifies that the local block exists and matches its CID before publishing a provider record.
- `FetchBlock` discovers providers, opens the PER block-exchange stream, receives the bytes, recomputes CIDv1/raw/SHA-256, and persists the block only after verification.
- `Replicate` implements the current `Replicator` port by storing and announcing the immutable record block.

The stream protocol is versioned as `/prismatec-per/block-exchange/1.0.0`. It uses bounded length-prefixed messages, a 32 MiB maximum block size, and a 30-second stream deadline. Provider data is treated as untrusted until the requested CID has been recomputed and matched.

## Composition

The application that owns the libp2p host and Kademlia service composes PER without transferring ownership:

```go
exchange, err := per.NewPeerBlockExchange(ipfsStore, libp2pHost, dht)
if err != nil {
    return err
}
dispatcher, err := per.NewOutboxDispatcher(ipfsStore, exchange)
if err != nil {
    return err
}
```

Here `dht` is the node's Kademlia DHT object, which implements `routing.ContentRouting`. The host and DHT lifecycle remain controlled by the application.

## Guarantees and limits

- CID verification happens before a fetched block is written to the local store.
- Missing providers, failed connections, malformed frames, oversized blocks, and CID mismatches are rejected.
- The adapter does not provide consensus, leader election, conflict resolution, or exactly-once delivery.
- The current `Replicator.Replicate(Record)` contract announces the record block only. It does not yet publish a complete entity commit DAG, RootCID head manifest, or automatic history synchronization. Those require a separate root-manifest and DAG-sync protocol.
- The DHT routing service must be bootstrapped and configured by the host application. Injecting a generic `ContentRouting` does not itself bootstrap a Kademlia network.
- The stream currently serves public CID-addressed blocks. Authorization and private-block encryption belong above this transport layer and must be designed before exposing confidential records to untrusted peers.

## Validation

The integration test creates two independent libp2p hosts and two independent Pebble-backed IPFS stores. It transfers a block through the stream handler, verifies the CID, and confirms that the receiver persisted the verified bytes. Provider discovery is supplied by a deterministic routing test double; a live multi-node Kademlia bootstrap test remains a separate network integration test.
