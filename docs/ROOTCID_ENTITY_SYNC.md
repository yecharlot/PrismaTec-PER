# RootCID Entity Synchronization

## Stable locator and mutable head

PER keeps the conceptual `RootCID` stable. A deterministic locator CID is derived from the domain-separated byte string:

```text
prismatec-per/root-locator/v1:<RootCID>
```

The locator is passed to the injected `routing.ContentRouting` service. A deployment may use PER native peer discovery (mDNS on a LAN or configured static peers across networks) or an optional DHT. It is a provider-discovery key, not the entity identity and not the current version.

A custodian serves an `EntityManifest` over `/prismatec-per/entity-manifest/1.0.0`. The manifest binds:

- schema version
- stable RootCID
- latest committed sequence
- latest commit CID
- latest causal evidence hash

The manifest is signed by the serving libp2p host identity. The receiver checks that the signer PeerID matches the connected provider and verifies the signature with the public key learned through the authenticated libp2p connection. This proves control of the transport identity, not authorization to custody a RootCID; custody authorization remains a separate trust-policy requirement. Provider discovery is not consensus.

## Publication

`EntitySync.ProvideEntity` announces the locator and every block reachable from the current commit head: commit manifests, record blocks, outbox envelopes, and the optional cognitive dependencies listed in each commit's `CognitiveCIDs`. Cognitive dependencies include individual Core belief blocks, the Mind inference block, and the source-evidence blocks referenced by those beliefs. Each announcement is made only after the local store verifies that the block matches its CID.

## Recovery

`EntitySync.SyncEntity` discovers providers for the RootCID locator, requests their manifests and selects the highest advertised sequence. Different heads at the same sequence are treated as equivocation and rejected.

It then retrieves the complete commit chain and every record/outbox/cognitive dependency. Before changing the local head, PER verifies:

- CIDv1/raw/SHA-256 for every block
- commit schema, RootCID, sequence and previous-commit links
- record state/evidence hashes and version continuity
- outbox RootCID, sequence, transition ID and deterministic message ID
- exact agreement between each commit's cognitive dependency index and the cognitive record
- canonical Core belief and Mind inference payloads against their own CIDs
- presence and CID integrity of every source-evidence block referenced by the cognitive record
- causal PreviousHash continuity from version 1 through the advertised head
- advertised head evidence hash

Only after all checks pass does one Pebble batch write the blocks, pins, outbox message indexes, RootCID index and new head. Remote blocks are staged in memory while the complete DAG is fetched and validated. If validation or transfer fails, those fetched blocks are not persisted; the receiver does not leave remote orphan blocks, partial outbox indexes, or a partial entity head. The final blocks, pins, outbox indexes, RootCID index, and new head are committed together in one Pebble batch. Existing local history is never rolled back to an older manifest.

## Runtime composition

The application owns the libp2p host and the selected discovery service. Kademlia is optional.

For automatic discovery on a LAN:

```go
discovery, err := per.NewPeerDiscovery(libp2pHost)
if err != nil { return err }
defer discovery.Close()

providerSync, err := per.NewEntitySync(ipfsStore, libp2pHost, discovery)
if err != nil { return err }
```

For Internet or managed networks, configure reachable peer multiaddresses instead:

```go
discovery, err := per.NewStaticPeerDiscovery(libp2pHost,
    peer.AddrInfo{ID: remotePeerID, Addrs: remotePeerAddrs},
)
if err != nil { return err }
defer discovery.Close()

consumerSync, err := per.NewEntitySyncWithCustodyAuthorizer(
    ipfsStore, libp2pHost, discovery, custodyPolicy,
)
if err != nil { return err }
```

A DHT implementing `routing.ContentRouting` remains a supported optional adapter. PER does not require a public DHT or a third-party rendezvous service. Discovery does not guarantee reachability: Internet peers still need a routable address, port forwarding, a VPN/private overlay, or a relay address that the operator controls.

## Guarantees and explicit limits

- RootCID remains distinct from NodeID and PeerID. Recovery uses the latest record's custody identity.
- CID verification establishes byte integrity; the signed manifest binds the advertised RootCID, version, head CID, evidence hash, and signer PeerID to the connected provider identity.
- A valid PeerID signature proves control of that transport identity, not that the peer is an authorized custodian. Applications must still define a custody trust policy before accepting untrusted providers.
- This protocol does not implement leader election, consensus, merge/conflict resolution, revocation, or exactly-once delivery.
- A malicious provider can advertise a false or stale head; signatures bind the manifest to its transport identity, while applications still need an explicit custody authorization policy to decide whether that identity may represent the RootCID.
- Equal-version conflicting heads are rejected. There is no automatic fork merge.
- Public block exchange must not be used for confidential records. Encryption, access control, and capability-based serving must be completed before private data is distributed.
- The native-discovery integration test uses two independent libp2p hosts and Pebble stores with configured peer addresses and no DHT. A separate LAN mDNS integration test runs where multicast is available and skips where the test environment blocks multicast. Internet NAT traversal and relay orchestration are not implemented or claimed by this phase.
