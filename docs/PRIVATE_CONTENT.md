# Private content, scoped capabilities, and key envelopes

## Confidentiality boundary

PER's public CID block store remains content-addressed. Private content is encrypted **before** it is stored or announced:

- AES-256-GCM with a fresh 96-bit random nonce per block
- domain-separated associated data binds ciphertext to its RootCID and namespace
- the CID is computed over the complete ciphertext envelope, never over plaintext
- ciphertext and the private RootCID/namespace marker are committed in one Pebble batch
- encryption keys are never written to IPFSStore, manifests, provider records, or capability tokens

`PrivateBlockStore.Put` returns the ciphertext CID. `PrivateBlockStore.Get` requires the same RootCID, namespace, and 256-bit key. A wrong key, wrong scope, malformed envelope, or authentication-tag failure is rejected.

## Network access control

The legacy public block protocol refuses any CID marked private. Private blocks are served only through `PrivatePeerBlockExchange`, which requires a signed capability on every request.

A `ContentCapability` is bound to:
- one RootCID and namespace
- one exact ciphertext CID
- one recipient PeerID
- an explicit operation set
- a not-before and expiry time
- a unique serial and issuer PeerID

The issuer signs the canonical payload with its libp2p Ed25519 identity. The serving node resolves the issuer through an explicit trusted-key resolver, verifies the signature and authenticated requester PeerID, checks the exact scope and operation, and consults its revocation store. Unknown issuers and missing/invalid grants fail closed.

The current durable revocation implementation is local to each IPFSStore. Operators must propagate revocation markers to every custodian that serves the content. Short capability lifetimes bound exposure while a node is offline. Revocation blocks future service; it cannot erase plaintext or keys already copied by an authorized recipient.

## Key delivery

Content keys can be wrapped for a recipient using:
- a recipient X25519 public key signed by that recipient's Ed25519 libp2p identity
- an ephemeral X25519 sender key
- HKDF-SHA-256 key derivation
- AES-256-GCM encryption
- a sender Ed25519 signature over the complete envelope

The envelope binds RootCID, namespace, CID, sender, and recipient. `OpenPrivateBlockKey` verifies both identity bindings and the sender signature before returning the key. The key envelope itself does not include plaintext key material.

PER exposes the cryptographic envelope API; applications deliver the envelope over an authenticated channel they control. This API does not automatically publish recipient key-agreement identities or distribute key envelopes through discovery.

## Composition

```go
privateStore, err := per.NewPrivateBlockStore(ipfsStore)
if err != nil { return err }

contentKey, err := per.GeneratePrivateBlockKey()
if err != nil { return err }

ciphertextCID, err := privateStore.Put(ctx, rootCID, "records/private", plaintext, contentKey)
if err != nil { return err }

// Sign a capability for the recipient and exact ciphertext CID.
serial, err := per.NewCapabilitySerial()
if err != nil { return err }
grant := per.ContentCapability{
    RootCID: rootCID,
    Namespace: "records/private",
    ContentCID: ciphertextCID,
    SubjectPeerID: recipientHost.ID().String(),
    Operations: []string{per.CapabilityRead},
    Serial: serial,
    NotBefore: time.Now().Add(-time.Minute),
    ExpiresAt: time.Now().Add(15*time.Minute),
}
if err := per.SignContentCapability(issuerHost, &grant); err != nil { return err }
capabilityToken, err := json.Marshal(grant)
if err != nil { return err }

// Configure a resolver with issuer keys trusted by this custodian.
resolver, err := per.NewStaticCapabilityKeyResolver(trustedIssuerKeys)
if err != nil { return err }
authorizer, err := per.NewSignedCapabilityAuthorizer(resolver, ipfsStore)
if err != nil { return err }
privateExchange, err := per.NewPrivatePeerBlockExchange(ipfsStore, libp2pHost, discovery, authorizer)
if err != nil { return err }
if err := privateExchange.ProvidePrivateBlock(ctx, ciphertextCID); err != nil { return err }

// Consumer fetches ciphertext with the capability, then decrypts locally.
ciphertext, err := consumerExchange.FetchPrivateBlock(ctx, rootCID, "records/private", ciphertextCID, capabilityToken)
if err != nil { return err }
_ = ciphertext
plaintext, err := consumerPrivateStore.Get(ctx, rootCID, "records/private", ciphertextCID, contentKey)
```

The example omits application-specific key-envelope transport and trust bootstrap. A private block remains ciphertext even when a node is authorized to fetch it.

## Security limits

- Encryption hides block contents, not CID, RootCID, namespace, timing, traffic volume, or availability metadata.
- Capabilities authorize a single exact CID in this version; namespace-wide grants and delegation chains are not implied.
- Revocation is durable locally but is not automatically gossiped to every custodian.
- Revocation cannot recall plaintext or a key already obtained by a recipient.
- The application must protect content keys and recipient X25519 private keys at rest and in memory.
- The public entity-history synchronization protocol is not silently converted to private mode. Applications must store confidential payloads as private blocks and keep their keys out of public entity records/manifests.
