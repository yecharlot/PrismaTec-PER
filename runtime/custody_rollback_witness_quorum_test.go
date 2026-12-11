package per

import (
	"context"
	"crypto/ed25519"
	"errors"
	"testing"

	"github.com/libp2p/go-libp2p/core/peer"
)

type testRollbackWitness struct {
	id         string
	domain     string
	key        ed25519.PublicKey
	checkpoint RollbackWitnessCheckpoint
	publishErr error
	readErr    error
}

func (w *testRollbackWitness) Validate() error {
	if w == nil || w.id == "" || len(w.key) != ed25519.PublicKeySize {
		return ErrInvalidConfig
	}
	return nil
}
func (w *testRollbackWitness) WitnessID() string            { return w.id }
func (w *testRollbackWitness) WitnessFailureDomain() string { return w.domain }
func (w *testRollbackWitness) WitnessConfigID() string {
	return w.id + "|" + w.domain + "|" + string(w.key)
}
func (w *testRollbackWitness) WitnessPublicKey() ed25519.PublicKey {
	return append(ed25519.PublicKey(nil), w.key...)
}
func (w *testRollbackWitness) PublishCheckpoint(_ context.Context, root RootCID, authority peer.ID, head CustodyLedgerHead, _ ed25519.PrivateKey) error {
	if w.publishErr != nil {
		return w.publishErr
	}
	w.checkpoint = RollbackWitnessCheckpoint{RootCID: root, AuthorityPeer: authority, Sequence: head.Version, HeadCID: head.HeadCID}
	return nil
}
func (w *testRollbackWitness) ReadCheckpoint(context.Context, RootCID, peer.ID) (RollbackWitnessCheckpoint, error) {
	if w.readErr != nil {
		return RollbackWitnessCheckpoint{}, w.readErr
	}
	return w.checkpoint, nil
}

func TestQuorumRollbackWitnessRequiresIndependentAgreement(t *testing.T) {
	keyA := make(ed25519.PublicKey, ed25519.PublicKeySize)
	keyB := make(ed25519.PublicKey, ed25519.PublicKeySize)
	keyB[0] = 1
	a := &testRollbackWitness{id: "provider-a-witness", domain: "provider-a/account-a", key: keyA}
	b := &testRollbackWitness{id: "provider-b-witness", domain: "provider-b/account-b", key: keyB}
	quorum := &QuorumRollbackWitness{Witnesses: []RollbackWitness{a, b}}
	if err := quorum.Validate(); err != nil {
		t.Fatalf("validate independent witness set: %v", err)
	}

	root := RootCID("root:quorum-witness")
	authority := peer.ID("test-authority-peer")
	head := CustodyLedgerHead{RootCID: root, Version: 7, HeadCID: "bafkreiquorumhead"}
	privateKey := make(ed25519.PrivateKey, ed25519.PrivateKeySize)
	if err := quorum.PublishCheckpoint(context.Background(), root, authority, head, privateKey); err != nil {
		t.Fatalf("publish to quorum: %v", err)
	}
	checkpoint, err := quorum.ReadCheckpoint(context.Background(), root, authority)
	if err != nil {
		t.Fatalf("read quorum checkpoint: %v", err)
	}
	if checkpoint.Sequence != head.Version || checkpoint.HeadCID != head.HeadCID {
		t.Fatalf("unexpected quorum checkpoint: %+v", checkpoint)
	}

	b.checkpoint.Sequence--
	if _, err := quorum.ReadCheckpoint(context.Background(), root, authority); !errors.Is(err, ErrRollbackWitnessRejected) {
		t.Fatalf("divergent witness state was not rejected: %v", err)
	}
	b.checkpoint = a.checkpoint
	b.publishErr = errors.New("witness unavailable")
	if err := quorum.PublishCheckpoint(context.Background(), root, authority, head, privateKey); !errors.Is(err, ErrRollbackWitnessRejected) {
		t.Fatalf("partial witness outage did not fail closed: %v", err)
	}
}

func TestQuorumRollbackWitnessRejectsDuplicateIdentityOrKey(t *testing.T) {
	key := make(ed25519.PublicKey, ed25519.PublicKeySize)
	a := &testRollbackWitness{id: "same", domain: "same-domain", key: key}
	b := &testRollbackWitness{id: "same", domain: "other-domain", key: append(ed25519.PublicKey(nil), key...)}
	if err := (&QuorumRollbackWitness{Witnesses: []RollbackWitness{a, b}}).Validate(); err == nil {
		t.Fatal("quorum accepted duplicate witness identity and key")
	}
}
