package per

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
)

type signedSetValueOperation struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

func (o signedSetValueOperation) Apply(state *MutableState) error {
	state.Set(o.Key, o.Value)
	return nil
}

type signedRecoveryStore struct{ *testPersister }

func (s signedRecoveryStore) LoadRecords(context.Context, RootCID) ([]Record, error) {
	return s.snapshot(), nil
}

func TestSignedTransitionBindsRootActorCapabilityVersionAndOperation(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authenticator, err := NewEd25519TransitionAuthenticator(map[string]ed25519.PublicKey{"owner": publicKey})
	if err != nil {
		t.Fatal(err)
	}
	outbox := newTestOutbox()
	persister := &testPersister{outbox: outbox}
	config := Config{
		Identity:  Identity{RootCID: "root:signed-entity", NodeID: "node:test", PeerID: "peer:test"},
		Authority: NewAuthority("owner", nil), Initial: map[string]string{"value": "before"},
		Authenticator: authenticator, Persister: persister, Outbox: outbox,
		RequireSignedTransitions: true,
	}
	entity, err := NewEntity(config)
	if err != nil {
		t.Fatal(err)
	}

	sign := func(root RootCID, candidate TransitionRequest) []byte {
		t.Helper()
		payload, err := TransitionSigningBytes(root, candidate)
		if err != nil {
			t.Fatal(err)
		}
		return ed25519.Sign(privateKey, payload)
	}
	bootstrap := TransitionRequest{
		ID: "signed-root-bootstrap", ActorID: "owner", Capability: RootAuthorityBootstrapCapability,
		ExpectedVersion: 0,
		Operation: BootstrapRootAuthorityOperation{RootCID: config.Identity.RootCID, EffectiveVersion: 1, OwnerActorID: "owner", OwnerPublicKey: publicKey},
	}
	bootstrap.ExpectedStateHash, err = ExpectedTransitionStateHash(config.Initial, bootstrap.Operation)
	if err != nil {
		t.Fatal(err)
	}
	bootstrap.AuthorizationSignature = sign(config.Identity.RootCID, bootstrap)
	if _, err := entity.RequestTransition(context.Background(), bootstrap); err != nil {
		t.Fatalf("bootstrap root authority: %v", err)
	}
	request := TransitionRequest{
		ID: "signed-transition-1", ActorID: "owner", Capability: "write",
		ExpectedVersion: 1, Operation: signedSetValueOperation{Key: "value", Value: "after"},
	}
	request.ExpectedStateHash, err = ExpectedTransitionStateHash(entity.Snapshot().Data(), request.Operation)
	if err != nil {
		t.Fatal(err)
	}

	// A signature for one entity cannot authorize another entity.
	wrongRoot := request
	wrongRoot.AuthorizationSignature = sign("root:other-entity", request)
	if _, err := entity.RequestTransition(context.Background(), wrongRoot); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("cross-root signature error = %v, want unauthorized", err)
	}

	// Capability, expected version, and operation are all part of the signed payload.
	request.AuthorizationSignature = sign(config.Identity.RootCID, request)
	wrongCapability := request
	wrongCapability.Capability = "admin"
	if _, err := entity.RequestTransition(context.Background(), wrongCapability); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("changed capability error = %v, want unauthorized", err)
	}
	wrongOperation := request
	wrongOperation.Operation = signedSetValueOperation{Key: "value", Value: "forged"}
	if _, err := entity.RequestTransition(context.Background(), wrongOperation); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("changed operation error = %v, want unauthorized", err)
	}
	wrongVersion := request
	wrongVersion.ExpectedVersion = 1
	if _, err := entity.RequestTransition(context.Background(), wrongVersion); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("changed version error = %v, want unauthorized", err)
	}
	if got := entity.Snapshot().Version; got != 1 {
		t.Fatalf("rejected signed proposals changed version to %d, want bootstrap version 1", got)
	}

	if _, err := entity.RequestTransition(context.Background(), request); err != nil {
		t.Fatalf("valid signed transition: %v", err)
	}
	if got, _ := entity.Snapshot().Value("value"); got != "after" {
		t.Fatalf("committed value = %q, want after", got)
	}
	record := persister.snapshot()[0]
	if record.Authorization == nil || record.Evidence.AuthorizationDigest != record.Authorization.PayloadDigest {
		t.Fatal("committed record does not bind its authorization proof")
	}
	if err := authenticator.VerifyTransitionAuthorization(context.Background(), record); err != nil {
		t.Fatalf("verify committed authorization: %v", err)
	}

	// Even a recomputed evidence chain cannot change the committed state under
	// the original signature: the owner signed the exact expected state hash.
	tamperedState := record
	tamperedState.Evidence.StateHash = strings.Repeat("0", 64)
	if err := authenticator.VerifyTransitionAuthorization(context.Background(), tamperedState); !errors.Is(err, ErrCorruptRecord) {
		t.Fatalf("changed committed state hash error = %v, want corrupt record", err)
	}

	// A stale but correctly signed request still cannot be replayed after commit.
	request.AuthorizationSignature = sign(config.Identity.RootCID, request)
	if _, err := entity.RequestTransition(context.Background(), request); !errors.Is(err, ErrStaleVersion) {
		t.Fatalf("replay error = %v, want stale version", err)
	}
}

func TestSignedTransitionRecoveryRejectsTamperedAuthorization(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authenticator, err := NewEd25519TransitionAuthenticator(map[string]ed25519.PublicKey{"owner": publicKey})
	if err != nil {
		t.Fatal(err)
	}
	outbox := newTestOutbox()
	base := &testPersister{outbox: outbox}
	store := signedRecoveryStore{testPersister: base}
	config := Config{
		Identity:  Identity{RootCID: "root:recover-signed", NodeID: "node:test", PeerID: "peer:test"},
		Authority: NewAuthority("owner", nil), Initial: map[string]string{"v": "0"},
		Authenticator: authenticator, Persister: store, Outbox: outbox,
		RequireSignedTransitions: true,
	}
	entity, err := NewEntity(config)
	if err != nil {
		t.Fatal(err)
	}
	bootstrap := TransitionRequest{
		ID: "recover-root-bootstrap", ActorID: "owner", Capability: RootAuthorityBootstrapCapability,
		ExpectedVersion: 0,
		Operation: BootstrapRootAuthorityOperation{RootCID: config.Identity.RootCID, EffectiveVersion: 1, OwnerActorID: "owner", OwnerPublicKey: publicKey},
	}
	bootstrap.ExpectedStateHash, err = ExpectedTransitionStateHash(config.Initial, bootstrap.Operation)
	if err != nil {
		t.Fatal(err)
	}
	bootstrapPayload, err := TransitionSigningBytes(config.Identity.RootCID, bootstrap)
	if err != nil {
		t.Fatal(err)
	}
	bootstrap.AuthorizationSignature = ed25519.Sign(privateKey, bootstrapPayload)
	if _, err := entity.RequestTransition(context.Background(), bootstrap); err != nil {
		t.Fatalf("bootstrap root authority: %v", err)
	}
	request := TransitionRequest{
		ID: "recover-signed-1", ActorID: "owner", Capability: "write",
		ExpectedVersion: 1, Operation: signedSetValueOperation{Key: "v", Value: "1"},
	}
	request.ExpectedStateHash, err = ExpectedTransitionStateHash(entity.Snapshot().Data(), request.Operation)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := TransitionSigningBytes(config.Identity.RootCID, request)
	if err != nil {
		t.Fatal(err)
	}
	request.AuthorizationSignature = ed25519.Sign(privateKey, payload)
	if _, err := entity.RequestTransition(context.Background(), request); err != nil {
		t.Fatal(err)
	}

	recovered, err := RecoverEntity(context.Background(), config)
	if err != nil {
		t.Fatalf("recover valid signed history: %v", err)
	}
	if recovered.Snapshot().Version != 1 {
		t.Fatalf("recovered version = %d, want 1", recovered.Snapshot().Version)
	}

	records := base.snapshot()
	records[len(records)-1].Authorization.Signature = "00"
	base.records = records
	if _, err := RecoverEntity(context.Background(), config); !errors.Is(err, ErrCorruptRecord) {
		t.Fatalf("tampered proof recovery error = %v, want corrupt record", err)
	}
}

func TestSignedTransitionModeRequiresProofCapableAuthenticator(t *testing.T) {
	_, err := NewEntity(Config{
		Identity:      Identity{RootCID: "root:strict"},
		Authenticator: &testAuthenticator{},
		Persister:     &testPersister{outbox: newTestOutbox()}, Outbox: newTestOutbox(),
		RequireSignedTransitions: true,
	})
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("strict mode without proof verifier error = %v, want invalid config", err)
	}
}
