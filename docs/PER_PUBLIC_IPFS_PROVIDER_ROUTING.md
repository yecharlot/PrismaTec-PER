# PER public IPFS provider routing boundary

## What is implemented

- `runtime/public_ipfs_kademlia.go` now creates the real public IPFS Amino Kademlia DHT over the caller-owned libp2p host and an explicit durable DHT datastore. It deliberately retains the standard `/ipfs/kad/1.0.0` protocol and default IPFS validators; it does not reuse PER's `/prismatec-per` ANS namespace.
- `OpenPublicIPFSDHTDatastore` opens a separate Pebble datastore with synchronous writes for provider/routing metadata; it is not the immutable block store and remains caller-owned. A restart test verifies its stored values survive reopen.
- The router exposes standard provider publication and lookup through PER's public-only policy adapter, plus explicit bootstrap and DHT shutdown. Operators may supply their own bootstrap peers or opt into the library's standard public IPFS bootstrap set with `UseDefaultBootstrapPeers`; the two settings cannot be mixed.
- `runtime/public_ipfs_kademlia_test.go` exercises provider announcement and discovery between two separate libp2p hosts and DHT instances using the actual Amino DHT implementation.

`runtime/public_ipfs_provider_routing.go` adds `PublicIPFSProviderRouting`, a PER policy adapter over libp2p's `routing.ContentRouting` interface.

- The wrapped implementation is supplied by the caller and remains caller-owned.
- It must be configured for the public IPFS content-routing namespace. PER ANS and private PER discovery are not valid substitutes.
- Provider lookup is bounded, deduplicated, and filters the local peer. It refuses to query public routing for a CID locally classified as private, and fails closed on other local-store errors. It does not treat a provider record as proof of possession or authority.
- `CommunicationIntelligence` remains responsible for dialing providers and negotiating the exact Bitswap protocol before advertising a usable provider.
- Provider publication first checks `IPFSStore.GetPublicBlock`. Missing, private, restricted, or unsupported CID content never reaches the wrapped router.
- Only raw CIDv1 blocks are currently supported by the native Bitswap engine.

## What is not claimed

This adapter does not instantiate a DHT, bootstrap a public IPFS routing network, persist provider records, or prove interoperability with public IPFS peers. A caller must provide a separately configured, standard IPFS public DHT implementation. Independent-process and live public-network interoperability remain open acceptance work.

The adapter deliberately has no `Close` method because it owns no goroutines or routing resources. Close the wrapped routing implementation only from its owner, after PER operations using it have stopped.

## Security boundary

Provider records are untrusted hints. Every candidate must pass authenticated libp2p connection and protocol negotiation. Every returned block must pass CID verification before persistence. The routing adapter does not grant custody, ownership, authorization, or permission to activate a RootCID transition.

Private blocks are never publicly announced by this adapter. PER's private peer exchange remains a separate, capability-gated path.
