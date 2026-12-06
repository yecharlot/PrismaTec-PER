# RootCID Entity Synchronization

## Stable locator and mutable head

PER keeps the conceptual `RootCID` stable. A deterministic locator CID is derived from the domain-separated byte string:

```text
prismatec-per/root-locator/v1:<RootCID>
```

The locator is announced through the injected `routing.ContentRouting` service (Kademlia DHT in a network runtime). It is a provider-discovery key, not the entity identity and not the current version.

A custodian serves an `EntityManifest` over `/prismatec-per/entity-manifest/1.0.0`. The manifest binds:

- schema version
- stable RootCID
- latest committed sequence
- latest commit CID
- latest causal evidence hash

The manifest is signed by the serving libp2p host identity. The receiver checks that the signer PeerID matches the connected provider and verifies the signature with the public key learned through the authenticated libp2p connection. This proves control of the transport identity, not authorization to custody a RootCID; custody authorization remains a separate trust-policy requirement. Provider discovery is not consensus.

## Publication

`EntitySync.ProvideEntity` announces the locator and every block reachable from the current commit head: commit manifests, record blocks and outbox envelopes. Each announcement is made only after the local store verifies that the block matches its CID.

## Recovery

`EntitySync.SyncEntity` discovers providers for the RootCID locator, requests their manifests and selects the highest advertised sequence. Different heads at the same sequence are treated as equivocation and rejected.

It then retrieves the complete commit chain and every record/outbox dependency. Before changing the local head, PER verifies:

- CIDv1/raw/SHA-256 for every block
- commit schema, RootCID, sequence and previous-commit links
- record state/evidence hashes and version continuity
- outbox RootCID, sequence, transition ID and deterministic message ID
- causal PreviousHash continuity from version 1 through the advertised head
- advertised head evidence hash

Only after all checks pass does one Pebble batch write the blocks, pins, outbox message indexes, RootCID index and new head. A failed transfer can leave verified orphan blocks cached, but it cannot expose a partial entity head. Existing local history is never rolled back to an older manifest.

## Runtime composition

The application still owns the libp2p host and Kademlia DHT:

```go
exchange, err := per.NewPeerBlockExchange(ipfsStore, libp2pHost, dht)
if err != nil { return err }

entitySync, err := per.NewEntitySync(ipfsStore, libp2pHost, dht)
if err != nil { return err }

if err := entitySync.ProvideEntity(ctx, rootCID); err != nil { return err }
manifest, err := entitySync.SyncEntity(ctx, rootCID)
```

The DHT must already be configured, bootstrapped and connected to the intended network. This library does not own its lifecycle.

## Guarantees and explicit limits

- RootCID remains distinct from NodeID and PeerID. Recovery uses the latest record's custody identity.
- CID verification establishes byte integrity; the signed manifest binds the advertised RootCID, version, head CID, evidence hash, and signer PeerID to the connected provider identity.
- A valid PeerID signature proves control of that transport identity, not that the peer is an authorized custodian. Applications must still define a custody trust policy before accepting untrusted providers.
- This protocol does not implement leader election, consensus, merge/conflict resolution, revocation, or exactly-once delivery.
- A malicious provider can advertise a false or stale head; signatures bind the manifest to its transport identity, while applications still need an explicit custody authorization policy to decide whether that identity may represent the RootCID.
- Equal-version conflicting heads are rejected. There is no automatic fork merge.
- Public block exchange must not be used for confidential records. Encryption, access control, and capability-based serving must be completed before private data is distributed.
- The current tests use two independent libp2p hosts and independent Pebble stores, with a deterministic provider-routing test double. A live multi-node Kademlia bootstrap test is still required before claiming production-ready DHT behavior.
