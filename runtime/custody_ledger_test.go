package per

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"path/filepath"
	"testing"
	"time"

	libp2pcrypto "github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

func custodyTestPeerID(t *testing.T) peer.ID {
	t.Helper()
	_, publicKey, err := libp2pcrypto.GenerateEd25519Key(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id, err := peer.IDFromPublicKey(publicKey)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestSignedCustodyLedgerGrantRevokeAndRestart(t *testing.T) {
	ctx := context.Background()
	authorityPublic, authorityPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	custodian := custodyTestPeerID(t)
	root := RootCID("root:signed-custody-ledger")
	path := filepath.Join(t.TempDir(), "custody-store")

	store, err := OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
	authorizer, err := NewSignedCustodyAuthorizer(store, root, authorityPublic)
	if err != nil {
		t.Fatal(err)
	}

	grant, err := SignCustodyStatement(authorityPrivate, root, 1, "", custodian, CustodyGrant, time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	grantHead, err := authorizer.Append(ctx, grant)
	if err != nil {
		t.Fatalf("append signed grant: %v", err)
	}
	if grantHead.Version != 1 || grantHead.HeadCID == "" {
		t.Fatalf("unexpected grant checkpoint: %+v", grantHead)
	}
	if err := authorizer.AuthorizeCustody(ctx, root, custodian); err != nil {
		t.Fatalf("signed grant not honored: %v", err)
	}

	revoke, err := SignCustodyStatement(authorityPrivate, root, 2, grantHead.HeadCID, custodian, CustodyRevoke, time.Date(2026, 12, 11, 10, 5, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	revokeHead, err := authorizer.Append(ctx, revoke)
	if err != nil {
		t.Fatalf("append signed revocation: %v", err)
	}
	if revokeHead.Version != 2 || revokeHead.HeadCID == grantHead.HeadCID {
		t.Fatalf("unexpected revocation checkpoint: %+v", revokeHead)
	}
	if err := authorizer.AuthorizeCustody(ctx, root, custodian); !errors.Is(err, ErrCustodyUnauthorized) {
		t.Fatalf("revoked custodian authorization error=%v, want ErrCustodyUnauthorized", err)
	}

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	recoveredPolicy, err := NewSignedCustodyAuthorizer(store, root, authorityPublic)
	if err != nil {
		t.Fatal(err)
	}
	if err := recoveredPolicy.AuthorizeCustody(ctx, root, custodian); !errors.Is(err, ErrCustodyUnauthorized) {
		t.Fatalf("revocation did not survive store restart: %v", err)
	}
	statements, err := recoveredPolicy.Statements(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 2 ||
		statements[0].Action != CustodyGrant ||
		statements[1].Action != CustodyRevoke ||
		statements[0].AuthorityPeer != statements[1].AuthorityPeer ||
		!statements[0].IssuedAt.Before(statements[1].IssuedAt) {
		t.Fatalf("signed custody audit history is incomplete or unordered: %+v", statements)
	}
}

func TestSignedCustodyLedgerRejectsReplayForkAndTampering(t *testing.T) {
	ctx := context.Background()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	custodian := custodyTestPeerID(t)
	store, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	root := RootCID("root:signed-custody-replay")
	authorizer, err := NewSignedCustodyAuthorizer(store, root, publicKey)
	if err != nil {
		t.Fatal(err)
	}
	issuedAt := time.Date(2026, 12, 11, 11, 0, 0, 0, time.UTC)
	grant, err := SignCustodyStatement(privateKey, root, 1, "", custodian, CustodyGrant, issuedAt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := authorizer.Append(ctx, grant); err != nil {
		t.Fatal(err)
	}
	if _, err := authorizer.Append(ctx, grant); !errors.Is(err, ErrCorruptRecord) {
		t.Fatalf("replayed grant error=%v, want ErrCorruptRecord", err)
	}

	fork, err := SignCustodyStatement(privateKey, root, 2, "bafkreiforkedpreviouscid", custodian, CustodyRevoke, issuedAt.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := authorizer.Append(ctx, fork); !errors.Is(err, ErrCorruptRecord) {
		t.Fatalf("forked chain error=%v, want ErrCorruptRecord", err)
	}

	tampered := grant
	tampered.Action = CustodyRevoke
	if _, err := authorizer.Append(ctx, tampered); !errors.Is(err, ErrCorruptRecord) {
		t.Fatalf("tampered signed statement error=%v, want ErrCorruptRecord", err)
	}
	if err := authorizer.AuthorizeCustody(ctx, RootCID("root:other"), custodian); !errors.Is(err, ErrCustodyUnauthorized) {
		t.Fatalf("cross-RootCID authorization error=%v, want ErrCustodyUnauthorized", err)
	}
	if err := authorizer.AuthorizeCustody(ctx, root, custodian); err != nil {
		t.Fatalf("invalid append attempts changed active grant: %v", err)
	}
}

func TestSignedCustodyLedgerRejectsWrongAuthorityAndInvalidConfiguration(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	otherPublic, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	store, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	root := RootCID("root:signed-custody-authority")
	if _, err := NewSignedCustodyAuthorizer(store, root, nil); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("empty authority key error=%v, want ErrInvalidConfig", err)
	}
	authorizer, err := NewSignedCustodyAuthorizer(store, root, publicKey)
	if err != nil {
		t.Fatal(err)
	}
	statement, err := SignCustodyStatement(privateKey, root, 1, "", custodyTestPeerID(t), CustodyGrant, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	wrongAuthority, err := NewSignedCustodyAuthorizer(store, root, otherPublic)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wrongAuthority.Append(context.Background(), statement); !errors.Is(err, ErrCorruptRecord) {
		t.Fatalf("wrong authority accepted statement: %v", err)
	}
	if _, err := authorizer.Append(context.Background(), statement); err != nil {
		t.Fatalf("correct authority rejected statement: %v", err)
	}
}
