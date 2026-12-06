package per

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestPrivateBlockStoreEncryptsAndBindsScope(t *testing.T) {
	ctx := context.Background()
	store, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	privateStore, err := NewPrivateBlockStore(store)
	if err != nil {
		t.Fatal(err)
	}
	key, err := GeneratePrivateBlockKey()
	if err != nil {
		t.Fatal(err)
	}
	plaintext := []byte("confidential entity payload")
	root, namespace := RootCID("root-private-a"), "entity/private"

	firstCID, err := privateStore.Put(ctx, root, namespace, plaintext, key)
	if err != nil {
		t.Fatal(err)
	}
	secondCID, err := privateStore.Put(ctx, root, namespace, plaintext, key)
	if err != nil {
		t.Fatal(err)
	}
	if firstCID == secondCID {
		t.Fatal("randomized AEAD nonce must produce distinct ciphertext CIDs")
	}
	ciphertext, err := store.GetBlock(ctx, firstCID)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ciphertext, plaintext) {
		t.Fatal("plaintext appeared in the content-addressed block")
	}
	if _, err := store.GetPublicBlock(ctx, firstCID); !errors.Is(err, ErrPrivateBlockRequired) {
		t.Fatalf("public block read error=%v, want ErrPrivateBlockRequired", err)
	}
	metadata, err := store.PrivateBlockMetadata(ctx, firstCID)
	if err != nil {
		t.Fatal(err)
	}
	if metadata.RootCID != root || metadata.Namespace != namespace {
		t.Fatalf("private metadata=%+v", metadata)
	}
	actual, err := privateStore.Get(ctx, root, namespace, firstCID, key)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(actual, plaintext) {
		t.Fatalf("plaintext=%q, want %q", actual, plaintext)
	}

	wrongKey, err := GeneratePrivateBlockKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := privateStore.Get(ctx, root, namespace, firstCID, wrongKey); !errors.Is(err, ErrPrivateContentAccessDenied) {
		t.Fatalf("wrong key error=%v, want access denied", err)
	}
	if _, err := privateStore.Get(ctx, RootCID("other-root"), namespace, firstCID, key); !errors.Is(err, ErrPrivateContentAccessDenied) {
		t.Fatalf("wrong RootCID error=%v, want access denied", err)
	}
	if _, err := privateStore.Get(ctx, root, "other-namespace", firstCID, key); !errors.Is(err, ErrPrivateContentAccessDenied) {
		t.Fatalf("wrong namespace error=%v, want access denied", err)
	}
}

func TestPrivateBlockStoreRejectsTamperedCiphertext(t *testing.T) {
	ctx := context.Background()
	store, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	privateStore, err := NewPrivateBlockStore(store)
	if err != nil {
		t.Fatal(err)
	}
	key, err := GeneratePrivateBlockKey()
	if err != nil {
		t.Fatal(err)
	}
	originalCID, err := privateStore.Put(ctx, RootCID("root-tamper"), "records", []byte("signed payload"), key)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := store.GetBlock(ctx, originalCID)
	if err != nil {
		t.Fatal(err)
	}
	envelope[len(envelope)-1] ^= 0x80
	tamperedCID, err := store.PutPrivateBlock(ctx, RootCID("root-tamper"), "records", envelope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := privateStore.Get(ctx, RootCID("root-tamper"), "records", tamperedCID, key); !errors.Is(err, ErrPrivateContentAccessDenied) {
		t.Fatalf("tampered ciphertext error=%v, want access denied", err)
	}
}

func TestContentCapabilityScopeExpirySignatureAndRevocation(t *testing.T) {
	ctx := context.Background()
	issuer, err := libp2p.New()
	if err != nil {
		t.Fatal(err)
	}
	defer issuer.Close()
	subject, err := libp2p.New()
	if err != nil {
		t.Fatal(err)
	}
	defer subject.Close()
	store, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	privateStore, err := NewPrivateBlockStore(store)
	if err != nil {
		t.Fatal(err)
	}
	key, err := GeneratePrivateBlockKey()
	if err != nil {
		t.Fatal(err)
	}
	root, namespace := RootCID("root-capability"), "records"
	contentCID, err := privateStore.Put(ctx, root, namespace, []byte("private record"), key)
	if err != nil {
		t.Fatal(err)
	}

	serial, err := NewCapabilitySerial()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	capability := ContentCapability{
		RootCID:       root,
		Namespace:     namespace,
		ContentCID:    contentCID,
		SubjectPeerID: subject.ID().String(),
		Operations:    []string{CapabilityRead},
		Serial:        serial,
		NotBefore:     now.Add(-time.Minute),
		ExpiresAt:     now.Add(time.Minute),
	}
	if err := SignContentCapability(issuer, &capability); err != nil {
		t.Fatal(err)
	}
	publicKey := issuer.Peerstore().PubKey(issuer.ID())
	resolver, err := NewStaticCapabilityKeyResolver(map[peer.ID]crypto.PubKey{issuer.ID(): publicKey})
	if err != nil {
		t.Fatal(err)
	}
	authorizer, err := NewSignedCapabilityAuthorizer(resolver, store)
	if err != nil {
		t.Fatal(err)
	}
	token, err := json.Marshal(capability)
	if err != nil {
		t.Fatal(err)
	}
	if err := authorizer.AuthorizeBlock(ctx, subject.ID(), root, namespace, contentCID, token); err != nil {
		t.Fatalf("valid capability rejected: %v", err)
	}
	if err := authorizer.AuthorizeBlock(ctx, issuer.ID(), root, namespace, contentCID, token); !errors.Is(err, ErrPrivateContentAccessDenied) {
		t.Fatalf("wrong subject error=%v, want access denied", err)
	}
	if err := authorizer.AuthorizeBlock(ctx, subject.ID(), root, "other", contentCID, token); !errors.Is(err, ErrPrivateContentAccessDenied) {
		t.Fatalf("wrong namespace error=%v, want access denied", err)
	}
	if err := VerifyContentCapability(ctx, capability, subject.ID(), root, namespace, contentCID, CapabilityWrite, publicKey, store, now); !errors.Is(err, ErrPrivateContentAccessDenied) {
		t.Fatalf("ungranted operation error=%v, want access denied", err)
	}
	if err := VerifyContentCapability(ctx, capability, subject.ID(), root, namespace, contentCID, CapabilityRead, publicKey, store, now.Add(2*time.Minute)); !errors.Is(err, ErrPrivateContentAccessDenied) {
		t.Fatalf("expired capability error=%v, want access denied", err)
	}

	tampered := capability
	tampered.Namespace = "other"
	if err := VerifyContentCapability(ctx, tampered, subject.ID(), root, "other", contentCID, CapabilityRead, publicKey, store, now); !errors.Is(err, ErrPrivateContentAccessDenied) {
		t.Fatalf("tampered capability error=%v, want access denied", err)
	}
	if err := store.RevokeCapability(ctx, issuer.ID().String(), serial); err != nil {
		t.Fatal(err)
	}
	if err := authorizer.AuthorizeBlock(ctx, subject.ID(), root, namespace, contentCID, token); !errors.Is(err, ErrPrivateContentAccessDenied) {
		t.Fatalf("revoked capability error=%v, want access denied", err)
	}
}

func TestPrivatePeerBlockExchangeRequiresCapabilityAndKeepsPublicPathClosed(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	providerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer providerHost.Close()
	consumerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumerHost.Close()

	providerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer providerStore.Close()
	consumerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer consumerStore.Close()
	providerPrivate, err := NewPrivateBlockStore(providerStore)
	if err != nil {
		t.Fatal(err)
	}
	consumerPrivate, err := NewPrivateBlockStore(consumerStore)
	if err != nil {
		t.Fatal(err)
	}
	key, err := GeneratePrivateBlockKey()
	if err != nil {
		t.Fatal(err)
	}
	root, namespace := RootCID("root-network-private"), "entity"
	plaintext := []byte("private block transferred only as ciphertext")
	contentCID, err := providerPrivate.Put(ctx, root, namespace, plaintext, key)
	if err != nil {
		t.Fatal(err)
	}

	serial, err := NewCapabilitySerial()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	capability := ContentCapability{
		RootCID: root, Namespace: namespace, ContentCID: contentCID,
		SubjectPeerID: consumerHost.ID().String(),
		Operations:    []string{CapabilityRead}, Serial: serial,
		NotBefore: now.Add(-time.Minute), ExpiresAt: now.Add(time.Minute),
	}
	if err := SignContentCapability(providerHost, &capability); err != nil {
		t.Fatal(err)
	}
	token, err := json.Marshal(capability)
	if err != nil {
		t.Fatal(err)
	}
	resolver, err := NewStaticCapabilityKeyResolver(map[peer.ID]crypto.PubKey{
		providerHost.ID(): providerHost.Peerstore().PubKey(providerHost.ID()),
	})
	if err != nil {
		t.Fatal(err)
	}
	authorizer, err := NewSignedCapabilityAuthorizer(resolver, providerStore)
	if err != nil {
		t.Fatal(err)
	}

	providerRouting := testContentRouting{}
	consumerRouting := testContentRouting{providers: []peer.AddrInfo{{ID: providerHost.ID(), Addrs: providerHost.Addrs()}}}
	publicProvider, err := NewPeerBlockExchange(providerStore, providerHost, providerRouting)
	if err != nil {
		t.Fatal(err)
	}
	providerExchange, err := NewPrivatePeerBlockExchange(providerStore, providerHost, providerRouting, authorizer)
	if err != nil {
		t.Fatal(err)
	}
	consumerExchange, err := NewPrivatePeerBlockExchange(consumerStore, consumerHost, consumerRouting, authorizer)
	if err != nil {
		t.Fatal(err)
	}

	if err := providerExchange.ProvidePrivateBlock(ctx, contentCID); err != nil {
		t.Fatal(err)
	}
	if private, err := providerStore.IsPrivateBlock(ctx, contentCID); err != nil || !private {
		t.Fatalf("provider block private=%v err=%v, want true", private, err)
	}
	if _, err := providerStore.GetBlock(ctx, contentCID); err != nil {
		t.Fatal(err)
	}

	// The public protocol must not expose ciphertext blocks through its old endpoint.
	publicConsumer, err := NewPeerBlockExchange(consumerStore, consumerHost, consumerRouting)
	if err != nil {
		t.Fatal(err)
	}
	if err := publicProvider.ProvideBlock(ctx, contentCID); !errors.Is(err, ErrPrivateBlockRequired) {
		t.Fatalf("public provide error=%v, want ErrPrivateBlockRequired", err)
	}

	if _, err := publicConsumer.FetchBlock(ctx, contentCID); err == nil {
		t.Fatal("public block protocol unexpectedly served a private CID")
	}
	if present, err := consumerStore.HasBlock(ctx, contentCID); err != nil || present {
		t.Fatalf("public request persisted private content: present=%v err=%v", present, err)
	}
	if _, err := consumerExchange.FetchPrivateBlock(ctx, root, namespace, contentCID, []byte("invalid capability")); err == nil {
		t.Fatal("invalid capability unexpectedly fetched private block")
	}
	ciphertext, err := consumerExchange.FetchPrivateBlock(ctx, root, namespace, contentCID, token)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ciphertext, plaintext) {
		t.Fatal("private transfer exposed plaintext")
	}

	// A cached private block must still enforce the capability and its revocation.
	cached, err := consumerExchange.FetchPrivateBlock(ctx, root, namespace, contentCID, token)
	if err != nil || !bytes.Equal(cached, ciphertext) {
		t.Fatalf("authorized local cache read failed: err=%v", err)
	}
	if _, err := consumerExchange.FetchPrivateBlock(ctx, root, namespace, contentCID, []byte("invalid capability")); !errors.Is(err, ErrPrivateContentAccessDenied) {
		t.Fatalf("unauthorized local cache read error=%v, want access denied", err)
	}
	if err := providerStore.RevokeCapability(ctx, providerHost.ID().String(), serial); err != nil {
		t.Fatal(err)
	}
	if _, err := consumerExchange.FetchPrivateBlock(ctx, root, namespace, contentCID, token); !errors.Is(err, ErrPrivateContentAccessDenied) {
		t.Fatalf("revoked local cache read error=%v, want access denied", err)
	}
	actual, err := consumerPrivate.Get(ctx, root, namespace, contentCID, key)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(actual, plaintext) {
		t.Fatalf("decrypted payload=%q, want %q", actual, plaintext)
	}
}
