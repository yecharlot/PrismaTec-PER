package per

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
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

func rootAuthorityAnchorForTest(t *testing.T, root RootCID, evidence Evidence, snapshot Snapshot) *RootAuthorityAnchor {
	t.Helper()
	encoded, exists := snapshot.Value(RootAuthorityStateKey)
	if !exists {
		t.Fatal("root authority state missing from snapshot")
	}
	var authority RootAuthorityState
	if err := json.Unmarshal([]byte(encoded), &authority); err != nil {
		t.Fatal(err)
	}
	anchor, err := NewRootAuthorityAnchor(root, evidence, authority)
	if err != nil {
		t.Fatal(err)
	}
	return &anchor
}

func signExpectedTransition(t *testing.T, root RootCID, state map[string]string, request *TransitionRequest, privateKey ed25519.PrivateKey) {
	t.Helper()
	expected, err := ExpectedTransitionStateHash(state, request.Operation)
	if err != nil {
		t.Fatal(err)
	}
	request.ExpectedStateHash = expected
	payload, err := TransitionSigningBytes(root, *request)
	if err != nil {
		t.Fatal(err)
	}
	request.AuthorizationSignature = ed25519.Sign(privateKey, payload)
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
	unbootstrapped := TransitionRequest{
		ID: "write-before-root-bootstrap", ActorID: "owner", Capability: "write",
		ExpectedVersion: 0, Operation: signedSetValueOperation{Key: "premature", Value: "denied"},
	}
	unbootstrapped.ExpectedStateHash, err = ExpectedTransitionStateHash(config.Initial, unbootstrapped.Operation)
	if err != nil {
		t.Fatal(err)
	}
	unbootstrapped.AuthorizationSignature = sign(config.Identity.RootCID, unbootstrapped)
	if _, err := entity.RequestTransition(context.Background(), unbootstrapped); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("pre-bootstrap transition error = %v, want unauthorized", err)
	}
	bootstrap := TransitionRequest{
		ID: "signed-root-bootstrap", ActorID: "owner", Capability: RootAuthorityBootstrapCapability,
		ExpectedVersion: 0,
		Operation:       BootstrapRootAuthorityOperation{RootCID: config.Identity.RootCID, EffectiveVersion: 1, OwnerActorID: "owner", OwnerPublicKey: publicKey},
	}
	bootstrap.ExpectedStateHash, err = ExpectedTransitionStateHash(config.Initial, bootstrap.Operation)
	if err != nil {
		t.Fatal(err)
	}
	bootstrap.AuthorizationSignature = sign(config.Identity.RootCID, bootstrap)
	bootstrapEvidence, err := entity.RequestTransition(context.Background(), bootstrap)
	if err != nil {
		t.Fatalf("bootstrap root authority: %v", err)
	}
	config.RootAuthorityAnchor = rootAuthorityAnchorForTest(t, config.Identity.RootCID, bootstrapEvidence, entity.Snapshot())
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
	wrongVersion.ExpectedVersion = 2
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
	record := persister.snapshot()[1]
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
		Operation:       BootstrapRootAuthorityOperation{RootCID: config.Identity.RootCID, EffectiveVersion: 1, OwnerActorID: "owner", OwnerPublicKey: publicKey},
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
	bootstrapEvidence, err := entity.RequestTransition(context.Background(), bootstrap)
	if err != nil {
		t.Fatalf("bootstrap root authority: %v", err)
	}
	config.RootAuthorityAnchor = rootAuthorityAnchorForTest(t, config.Identity.RootCID, bootstrapEvidence, entity.Snapshot())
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
	if recovered.Snapshot().Version != 2 {
		t.Fatalf("recovered version = %d, want 2", recovered.Snapshot().Version)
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

func TestRootAuthorityDelegationExpiresAndRevokes(t *testing.T) {
	ownerPublic, ownerPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	delegatePublic, delegatePrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authenticator, err := NewEd25519TransitionAuthenticator(map[string]ed25519.PublicKey{
		"owner": ownerPublic, "delegate": delegatePublic,
	})
	if err != nil {
		t.Fatal(err)
	}
	outbox := newTestOutbox()
	base := &testPersister{outbox: outbox}
	store := signedRecoveryStore{testPersister: base}
	config := Config{
		Identity:      Identity{RootCID: "root:delegation-lifecycle"},
		Authority:     NewAuthority("owner", nil),
		Initial:       map[string]string{"seed": "0"},
		Authenticator: authenticator, Persister: store, Outbox: outbox,
		RequireSignedTransitions: true,
	}
	entity, err := NewEntity(config)
	if err != nil {
		t.Fatal(err)
	}

	untrustedOwnerKey, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	untrustedBootstrap := TransitionRequest{
		ID: "bootstrap-untrusted-owner-key", ActorID: "owner", Capability: RootAuthorityBootstrapCapability,
		ExpectedVersion: 0,
		Operation:       BootstrapRootAuthorityOperation{RootCID: config.Identity.RootCID, EffectiveVersion: 1, OwnerActorID: "owner", OwnerPublicKey: untrustedOwnerKey},
	}
	signExpectedTransition(t, config.Identity.RootCID, config.Initial, &untrustedBootstrap, ownerPrivate)
	if _, err := entity.RequestTransition(context.Background(), untrustedBootstrap); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("self-asserted owner key error = %v, want unauthorized", err)
	}

	bootstrap := TransitionRequest{
		ID: "delegation-bootstrap", ActorID: "owner", Capability: RootAuthorityBootstrapCapability,
		ExpectedVersion: 0,
		Operation:       BootstrapRootAuthorityOperation{RootCID: config.Identity.RootCID, EffectiveVersion: 1, OwnerActorID: "owner", OwnerPublicKey: ownerPublic},
	}
	signExpectedTransition(t, config.Identity.RootCID, config.Initial, &bootstrap, ownerPrivate)
	bootstrapEvidence, err := entity.RequestTransition(context.Background(), bootstrap)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	config.RootAuthorityAnchor = rootAuthorityAnchorForTest(t, config.Identity.RootCID, bootstrapEvidence, entity.Snapshot())

	grantShort := TransitionRequest{
		ID: "grant-short", ActorID: "owner", Capability: RootAuthorityDelegateCapability,
		ExpectedVersion: 1,
		Operation: GrantRootCapabilitiesOperation{EffectiveVersion: 2, Delegation: RootCapabilityDelegation{
			ID: "short", ActorID: "delegate", PublicKey: hex.EncodeToString(delegatePublic),
			Capabilities: []string{"model:write"}, ValidFromVersion: 2, ExpiresAfterVersion: 3,
		}},
	}
	signExpectedTransition(t, config.Identity.RootCID, entity.Snapshot().Data(), &grantShort, ownerPrivate)
	if _, err := entity.RequestTransition(context.Background(), grantShort); err != nil {
		t.Fatalf("grant expiring delegation: %v", err)
	}

	delegateAuthorityAttempt := TransitionRequest{
		ID: "delegate-attempts-revoke", ActorID: "delegate", Capability: RootAuthorityRevokeCapability,
		ExpectedVersion: 2, Operation: RevokeRootCapabilitiesOperation{EffectiveVersion: 3, DelegationID: "short"},
	}
	signExpectedTransition(t, config.Identity.RootCID, entity.Snapshot().Data(), &delegateAuthorityAttempt, delegatePrivate)
	if _, err := entity.RequestTransition(context.Background(), delegateAuthorityAttempt); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("delegate authority mutation error = %v, want unauthorized", err)
	}

	delegated := TransitionRequest{
		ID: "delegate-write", ActorID: "delegate", Capability: "model:write",
		ExpectedVersion: 2, Operation: signedSetValueOperation{Key: "delegated", Value: "accepted"},
	}
	signExpectedTransition(t, config.Identity.RootCID, entity.Snapshot().Data(), &delegated, delegatePrivate)
	if _, err := entity.RequestTransition(context.Background(), delegated); err != nil {
		t.Fatalf("active delegated transition: %v", err)
	}

	expired := TransitionRequest{
		ID: "delegate-after-expiry", ActorID: "delegate", Capability: "model:write",
		ExpectedVersion: 3, Operation: signedSetValueOperation{Key: "expired", Value: "rejected"},
	}
	signExpectedTransition(t, config.Identity.RootCID, entity.Snapshot().Data(), &expired, delegatePrivate)
	if _, err := entity.RequestTransition(context.Background(), expired); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expired delegation error = %v, want unauthorized", err)
	}

	grantLong := TransitionRequest{
		ID: "grant-long", ActorID: "owner", Capability: RootAuthorityDelegateCapability,
		ExpectedVersion: 3,
		Operation: GrantRootCapabilitiesOperation{EffectiveVersion: 4, Delegation: RootCapabilityDelegation{
			ID: "long", ActorID: "delegate", PublicKey: hex.EncodeToString(delegatePublic),
			Capabilities: []string{"model:write"}, ValidFromVersion: 4, ExpiresAfterVersion: 10,
		}},
	}
	signExpectedTransition(t, config.Identity.RootCID, entity.Snapshot().Data(), &grantLong, ownerPrivate)
	if _, err := entity.RequestTransition(context.Background(), grantLong); err != nil {
		t.Fatalf("grant revocable delegation: %v", err)
	}

	revoke := TransitionRequest{
		ID: "revoke-long", ActorID: "owner", Capability: RootAuthorityRevokeCapability,
		ExpectedVersion: 4, Operation: RevokeRootCapabilitiesOperation{EffectiveVersion: 5, DelegationID: "long"},
	}
	signExpectedTransition(t, config.Identity.RootCID, entity.Snapshot().Data(), &revoke, ownerPrivate)
	if _, err := entity.RequestTransition(context.Background(), revoke); err != nil {
		t.Fatalf("revoke delegation: %v", err)
	}

	afterRevoke := TransitionRequest{
		ID: "delegate-after-revocation", ActorID: "delegate", Capability: "model:write",
		ExpectedVersion: 5, Operation: signedSetValueOperation{Key: "revoked", Value: "rejected"},
	}
	signExpectedTransition(t, config.Identity.RootCID, entity.Snapshot().Data(), &afterRevoke, delegatePrivate)
	if _, err := entity.RequestTransition(context.Background(), afterRevoke); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("revoked delegation error = %v, want unauthorized", err)
	}

	recovered, err := RecoverEntity(context.Background(), config)
	if err != nil {
		t.Fatalf("recover authority history: %v", err)
	}
	if recovered.Snapshot().Version != 5 {
		t.Fatalf("recovered version = %d, want 5", recovered.Snapshot().Version)
	}
	if _, exists := recovered.Snapshot().Value("expired"); exists {
		t.Fatal("expired delegate unexpectedly changed state")
	}
	if _, exists := recovered.Snapshot().Value("revoked"); exists {
		t.Fatal("revoked delegate unexpectedly changed state")
	}
}

func TestRootAuthorityOwnerKeyRotationPreservesRootCID(t *testing.T) {
	ownerPublic, ownerPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	nextPublic, nextPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authenticator, err := NewEd25519TransitionAuthenticator(map[string]ed25519.PublicKey{
		"owner": ownerPublic, "owner-next": nextPublic,
	})
	if err != nil {
		t.Fatal(err)
	}
	outbox := newTestOutbox()
	base := &testPersister{outbox: outbox}
	store := signedRecoveryStore{testPersister: base}
	config := Config{
		Identity:      Identity{RootCID: "root:owner-rotation"},
		Authority:     NewAuthority("owner", nil),
		Initial:       map[string]string{"seed": "0"},
		Authenticator: authenticator, Persister: store, Outbox: outbox,
		RequireSignedTransitions: true,
	}
	entity, err := NewEntity(config)
	if err != nil {
		t.Fatal(err)
	}
	bootstrap := TransitionRequest{
		ID: "rotation-bootstrap", ActorID: "owner", Capability: RootAuthorityBootstrapCapability,
		ExpectedVersion: 0,
		Operation:       BootstrapRootAuthorityOperation{RootCID: config.Identity.RootCID, EffectiveVersion: 1, OwnerActorID: "owner", OwnerPublicKey: ownerPublic},
	}
	signExpectedTransition(t, config.Identity.RootCID, config.Initial, &bootstrap, ownerPrivate)
	bootstrapEvidence, err := entity.RequestTransition(context.Background(), bootstrap)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	config.RootAuthorityAnchor = rootAuthorityAnchorForTest(t, config.Identity.RootCID, bootstrapEvidence, entity.Snapshot())

	rotate := TransitionRequest{
		ID: "rotate-owner-key", ActorID: "owner", Capability: RootAuthorityRotateCapability,
		ExpectedVersion: 1,
		Operation:       RotateRootAuthorityOperation{EffectiveVersion: 2, OwnerActorID: "owner-next", OwnerPublicKey: nextPublic},
	}
	signExpectedTransition(t, config.Identity.RootCID, entity.Snapshot().Data(), &rotate, ownerPrivate)
	if _, err := entity.RequestTransition(context.Background(), rotate); err != nil {
		t.Fatalf("rotate owner key: %v", err)
	}
	if entity.Identity().RootCID != config.Identity.RootCID {
		t.Fatal("owner key rotation changed the entity RootCID")
	}

	oldOwnerRequest := TransitionRequest{
		ID: "old-owner-after-rotation", ActorID: "owner", Capability: "write",
		ExpectedVersion: 2, Operation: signedSetValueOperation{Key: "old", Value: "denied"},
	}
	signExpectedTransition(t, config.Identity.RootCID, entity.Snapshot().Data(), &oldOwnerRequest, ownerPrivate)
	if _, err := entity.RequestTransition(context.Background(), oldOwnerRequest); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("old owner after rotation error = %v, want unauthorized", err)
	}

	newOwnerRequest := TransitionRequest{
		ID: "new-owner-after-rotation", ActorID: "owner-next", Capability: "write",
		ExpectedVersion: 2, Operation: signedSetValueOperation{Key: "new", Value: "accepted"},
	}
	signExpectedTransition(t, config.Identity.RootCID, entity.Snapshot().Data(), &newOwnerRequest, nextPrivate)
	if _, err := entity.RequestTransition(context.Background(), newOwnerRequest); err != nil {
		t.Fatalf("new owner after rotation: %v", err)
	}

	recovered, err := RecoverEntity(context.Background(), config)
	if err != nil {
		t.Fatalf("recover rotated owner history: %v", err)
	}
	if recovered.Identity().RootCID != config.Identity.RootCID || recovered.Snapshot().Version != 3 {
		t.Fatalf("recovered identity/version = %s/%d", recovered.Identity().RootCID, recovered.Snapshot().Version)
	}
	if _, exists := recovered.Snapshot().Value("old"); exists {
		t.Fatal("old owner unexpectedly committed after rotation")
	}
	if value, exists := recovered.Snapshot().Value("new"); !exists || value != "accepted" {
		t.Fatalf("new owner state = %q, exists=%v", value, exists)
	}
}

func TestStrictModeRejectsPreseededRootAuthorityState(t *testing.T) {
	outbox := newTestOutbox()
	publicKey, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authenticator, err := NewEd25519TransitionAuthenticator(map[string]ed25519.PublicKey{"owner": publicKey})
	if err != nil {
		t.Fatal(err)
	}
	_, err = NewEntity(Config{
		Identity:                 Identity{RootCID: "root:preseeded-authority"},
		Initial:                  map[string]string{RootAuthorityStateKey: ""},
		Authenticator:            authenticator,
		Persister:                &testPersister{outbox: outbox},
		Outbox:                   outbox,
		RequireSignedTransitions: true,
	})
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("strict mode with preseeded authority error = %v, want invalid config", err)
	}
}

func TestRootAuthorityBootstrapAdoptsLegacyHistoryWithSignedHead(t *testing.T) {
	ownerPublic, ownerPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authenticator, err := NewEd25519TransitionAuthenticator(map[string]ed25519.PublicKey{"owner": ownerPublic})
	if err != nil {
		t.Fatal(err)
	}
	outbox := newTestOutbox()
	base := &testPersister{outbox: outbox}
	store := signedRecoveryStore{testPersister: base}
	legacyConfig := Config{
		Identity:      Identity{RootCID: "root:legacy-adoption"},
		Authority:     NewAuthority("owner", nil),
		Initial:       map[string]string{"seed": "0"},
		Authenticator: authenticator, Persister: store, Outbox: outbox,
	}
	legacyEntity, err := NewEntity(legacyConfig)
	if err != nil {
		t.Fatal(err)
	}
	legacyRequest := TransitionRequest{
		ID: "legacy-before-bootstrap", ActorID: "owner", Capability: "write",
		ExpectedVersion: 0, Operation: signedSetValueOperation{Key: "legacy", Value: "retained"},
	}
	legacyEvidence, err := legacyEntity.RequestTransition(context.Background(), legacyRequest)
	if err != nil {
		t.Fatalf("legacy transition: %v", err)
	}

	strictConfig := legacyConfig
	strictConfig.RequireSignedTransitions = true
	if _, err := RecoverEntity(context.Background(), strictConfig); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("legacy recovery without explicit migration flag = %v, want invalid config", err)
	}
	strictConfig.AllowRootAuthorityBootstrapMigration = true
	adopted, err := RecoverEntity(context.Background(), strictConfig)
	if err != nil {
		t.Fatalf("recover legacy prefix before bootstrap: %v", err)
	}
	if adopted.Snapshot().Version != 1 {
		t.Fatalf("adopted legacy version = %d, want 1", adopted.Snapshot().Version)
	}
	bootstrap := TransitionRequest{
		ID: "adopt-legacy-history", ActorID: "owner", Capability: RootAuthorityBootstrapCapability,
		ExpectedVersion: 1,
		Operation: BootstrapRootAuthorityOperation{
			RootCID: strictConfig.Identity.RootCID, EffectiveVersion: 2,
			LegacyHeadHash: legacyEvidence.Hash, OwnerActorID: "owner", OwnerPublicKey: ownerPublic,
		},
	}
	signExpectedTransition(t, strictConfig.Identity.RootCID, adopted.Snapshot().Data(), &bootstrap, ownerPrivate)
	bootstrapEvidence, err := adopted.RequestTransition(context.Background(), bootstrap)
	if err != nil {
		t.Fatalf("signed legacy adoption: %v", err)
	}
	if _, err := RecoverEntity(context.Background(), strictConfig); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("strict recovery without pinned bootstrap anchor = %v, want invalid config", err)
	}
	strictConfig.RootAuthorityAnchor = rootAuthorityAnchorForTest(t, strictConfig.Identity.RootCID, bootstrapEvidence, adopted.Snapshot())
	strictConfig.AllowRootAuthorityBootstrapMigration = false
	legacyRecovery := strictConfig
	legacyRecovery.RequireSignedTransitions = false
	legacyRecovery.RootAuthorityAnchor = nil
	if _, err := RecoverEntity(context.Background(), legacyRecovery); !errors.Is(err, ErrStrictAuthorityRequired) {
		t.Fatalf("legacy recovery of RootCID authority history = %v, want strict authority required", err)
	}

	recovered, err := RecoverEntity(context.Background(), strictConfig)
	if err != nil {
		t.Fatalf("recover adopted history: %v", err)
	}
	if recovered.Snapshot().Version != 2 {
		t.Fatalf("recovered version = %d, want 2", recovered.Snapshot().Version)
	}
	encoded, exists := recovered.Snapshot().Value(RootAuthorityStateKey)
	if !exists {
		t.Fatal("recovered root authority state is missing")
	}
	var authority RootAuthorityState
	if err := json.Unmarshal([]byte(encoded), &authority); err != nil {
		t.Fatal(err)
	}
	if authority.BootstrappedAtVersion != 2 || authority.LegacyHeadHash != legacyEvidence.Hash {
		t.Fatalf("legacy adoption marker = version %d, head %q", authority.BootstrappedAtVersion, authority.LegacyHeadHash)
	}
	if value, exists := recovered.Snapshot().Value("legacy"); !exists || value != "retained" {
		t.Fatalf("legacy state after adoption = %q, exists=%v", value, exists)
	}
}

func TestLegacyModeCannotCreateOrRecoverRootAuthorityState(t *testing.T) {
	publicKey, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authenticator, err := NewEd25519TransitionAuthenticator(map[string]ed25519.PublicKey{"owner": publicKey})
	if err != nil {
		t.Fatal(err)
	}
	outbox := newTestOutbox()
	store := &testPersister{outbox: outbox}
	config := Config{
		Identity:      Identity{RootCID: "root:legacy-authority-bypass"},
		Authority:     NewAuthority("owner", nil),
		Authenticator: authenticator, Persister: store, Outbox: outbox,
	}
	entity, err := NewEntity(config)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(context.Background(), TransitionRequest{
		ID: "legacy-authority-injection", ActorID: "owner", Capability: "write",
		ExpectedVersion: 0, Operation: signedSetValueOperation{Key: RootAuthorityStateKey, Value: "{}"},
	}); !errors.Is(err, ErrStrictAuthorityRequired) {
		t.Fatalf("legacy authority injection error = %v, want strict authority required", err)
	}
	if entity.Snapshot().Version != 0 {
		t.Fatal("legacy authority injection changed entity version")
	}
	config.Initial = map[string]string{RootAuthorityStateKey: "{}"}
	if _, err := NewEntity(config); !errors.Is(err, ErrStrictAuthorityRequired) {
		t.Fatalf("legacy preseeded authority error = %v, want strict authority required", err)
	}
}

func TestLegacyRecoveryRejectsSignedTransitionHistory(t *testing.T) {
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
		Identity:      Identity{RootCID: "root:signed-legacy-history"},
		Authority:     NewAuthority("owner", nil),
		Authenticator: authenticator, Persister: store, Outbox: outbox,
	}
	entity, err := NewEntity(config)
	if err != nil {
		t.Fatal(err)
	}
	request := TransitionRequest{
		ID: "signed-but-not-bootstrapped", ActorID: "owner", Capability: "write",
		ExpectedVersion: 0, Operation: signedSetValueOperation{Key: "value", Value: "signed"},
	}
	signExpectedTransition(t, config.Identity.RootCID, nil, &request, privateKey)
	if _, err := entity.RequestTransition(context.Background(), request); err != nil {
		t.Fatalf("signed legacy transition: %v", err)
	}
	if _, err := RecoverEntity(context.Background(), config); !errors.Is(err, ErrStrictAuthorityRequired) {
		t.Fatalf("legacy recovery accepted signed history: %v", err)
	}
}
