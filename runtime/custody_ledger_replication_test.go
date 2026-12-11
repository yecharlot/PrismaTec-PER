package per

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	libp2pcrypto "github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestSyncCustodyLedgerPropagatesGrantAndRevocation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	authorityPublic, authorityPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authorityLibp2pKey, err := libp2pcrypto.UnmarshalEd25519PrivateKey(authorityPrivate)
	if err != nil {
		t.Fatal(err)
	}
	authorityHost, err := libp2p.New(libp2p.Identity(authorityLibp2pKey), libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer authorityHost.Close()
	consumerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumerHost.Close()

	const root RootCID = "root:ledger-sync"
	custodian := custodyTestPeerID(t)
	authorityStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer authorityStore.Close()
	consumerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer consumerStore.Close()

	authorityPolicy, err := NewSignedCustodyAuthorizer(authorityStore, root, authorityPublic)
	if err != nil {
		t.Fatal(err)
	}
	consumerPolicy, err := NewSignedCustodyAuthorizer(consumerStore, root, authorityPublic)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := SignCustodyStatement(authorityPrivate, root, 1, "", custodian, CustodyGrant, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	grantHead, err := authorityPolicy.Append(ctx, grant)
	if err != nil {
		t.Fatal(err)
	}
	if err := RegisterCustodyLedgerSync(authorityHost, authorityPolicy, authorityPrivate, consumerHost.ID()); err != nil {
		t.Fatal(err)
	}
	authorityInfo := peer.AddrInfo{ID: authorityHost.ID(), Addrs: authorityHost.Addrs()}
	synced, err := SyncCustodyLedger(ctx, consumerHost, authorityInfo, consumerPolicy)
	if err != nil {
		t.Fatalf("sync signed grant: %v", err)
	}
	if synced.Version != 1 || synced.HeadCID != grantHead.HeadCID {
		t.Fatalf("unexpected synchronized grant head: %+v", synced)
	}
	if err := consumerPolicy.AuthorizeCustody(ctx, root, custodian); err != nil {
		t.Fatalf("synchronized grant not active: %v", err)
	}

	revoke, err := SignCustodyStatement(authorityPrivate, root, 2, grantHead.HeadCID, custodian, CustodyRevoke, time.Now().Add(time.Second).UTC())
	if err != nil {
		t.Fatal(err)
	}
	revokeHead, err := authorityPolicy.Append(ctx, revoke)
	if err != nil {
		t.Fatal(err)
	}
	synced, err = SyncCustodyLedger(ctx, consumerHost, authorityInfo, consumerPolicy)
	if err != nil {
		t.Fatalf("sync signed revocation: %v", err)
	}
	if synced.Version != 2 || synced.HeadCID != revokeHead.HeadCID {
		t.Fatalf("unexpected synchronized revocation head: %+v", synced)
	}
	if err := consumerPolicy.AuthorizeCustody(ctx, root, custodian); !errors.Is(err, ErrCustodyUnauthorized) {
		t.Fatalf("revocation did not propagate: %v", err)
	}
}

func TestSyncCustodyLedgerRejectsWrongAuthorityAndPreservesEmptyHead(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	otherPublic, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authorityLibp2pKey, err := libp2pcrypto.UnmarshalEd25519PrivateKey(privateKey)
	if err != nil {
		t.Fatal(err)
	}
	authorityHost, err := libp2p.New(libp2p.Identity(authorityLibp2pKey), libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer authorityHost.Close()
	consumerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumerHost.Close()
	unauthorizedHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer unauthorizedHost.Close()

	authorityStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer authorityStore.Close()
	consumerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer consumerStore.Close()
	const root RootCID = "root:ledger-sync-reject"
	authorityPolicy, err := NewSignedCustodyAuthorizer(authorityStore, root, publicKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := RegisterCustodyLedgerSync(authorityHost, authorityPolicy, privateKey, consumerHost.ID()); err != nil {
		t.Fatal(err)
	}

	wrongPolicy := mustCustodyPolicy(t, consumerStore, root, otherPublic)
	authorityInfo := peer.AddrInfo{ID: authorityHost.ID(), Addrs: authorityHost.Addrs()}
	if _, err := SyncCustodyLedger(ctx, consumerHost, authorityInfo, wrongPolicy); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("wrong pinned authority error=%v, want ErrInvalidConfig", err)
	}
	policy := mustCustodyPolicy(t, consumerStore, root, publicKey)
	if _, err := SyncCustodyLedger(ctx, unauthorizedHost, authorityInfo, policy); err == nil {
		t.Fatal("unprovisioned peer synchronized the private custody ledger")
	}
	head, err := SyncCustodyLedger(ctx, consumerHost, authorityInfo, policy)
	if err != nil || head.Version != 0 || head.HeadCID != "" {
		t.Fatalf("empty ledger synchronization head=%+v err=%v", head, err)
	}
}

func TestFreshCustodyAuthorizerRejectsCachedGrantWhenAuthorityOffline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authorityKey, err := libp2pcrypto.UnmarshalEd25519PrivateKey(privateKey)
	if err != nil {
		t.Fatal(err)
	}
	authorityHost, err := libp2p.New(libp2p.Identity(authorityKey), libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	consumerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumerHost.Close()
	store, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	const root RootCID = "root:fresh-custody-offline"
	policy, err := NewSignedCustodyAuthorizer(store, root, publicKey)
	if err != nil {
		t.Fatal(err)
	}
	custodian := custodyTestPeerID(t)
	grant, err := SignCustodyStatement(privateKey, root, 1, "", custodian, CustodyGrant, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := policy.Append(ctx, grant); err != nil {
		t.Fatal(err)
	}
	fresh, err := NewFreshSignedCustodyAuthorizer(
		consumerHost,
		peer.AddrInfo{ID: authorityHost.ID(), Addrs: authorityHost.Addrs()},
		policy,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := authorityHost.Close(); err != nil {
		t.Fatal(err)
	}
	if err := fresh.AuthorizeCustody(ctx, root, custodian); !errors.Is(err, ErrCustodyUnauthorized) {
		t.Fatalf("cached grant authorized while authority was offline: %v", err)
	}
}


func TestCustodyLedgerSuffixAppendIsAtomic(t *testing.T) {
	ctx := context.Background()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	store, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	const root RootCID = "root:ledger-suffix-atomic"
	policy, err := NewSignedCustodyAuthorizer(store, root, publicKey)
	if err != nil {
		t.Fatal(err)
	}
	custodian := custodyTestPeerID(t)
	issuedAt := time.Now().UTC()
	grant, err := SignCustodyStatement(privateKey, root, 1, "", custodian, CustodyGrant, issuedAt)
	if err != nil {
		t.Fatal(err)
	}
	grantCID, _, err := custodyStatementCID(grant)
	if err != nil {
		t.Fatal(err)
	}
	revoke, err := SignCustodyStatement(privateKey, root, 2, grantCID, custodian, CustodyRevoke, issuedAt.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	revoke.Action = CustodyGrant
	if err := policy.appendCustodySuffixAtomically(ctx, []CustodyStatement{grant, revoke}); !errors.Is(err, ErrCorruptRecord) {
		t.Fatalf("invalid suffix error=%v, want ErrCorruptRecord", err)
	}
	head, err := policy.Head(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if head.Version != 0 || head.HeadCID != "" {
		t.Fatalf("failed suffix partially advanced checkpoint: %+v", head)
	}
	statements, err := policy.Statements(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 0 {
		t.Fatalf("failed suffix partially persisted events: %+v", statements)
	}
}

func mustCustodyPolicy(t *testing.T, store *IPFSStore, root RootCID, key ed25519.PublicKey) *SignedCustodyAuthorizer {
	t.Helper()
	policy, err := NewSignedCustodyAuthorizer(store, root, key)
	if err != nil {
		t.Fatal(err)
	}
	return policy
}
