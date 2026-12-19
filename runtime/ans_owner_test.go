package per

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"
)

type ansOwnerTestAuthenticator struct{}

func (ansOwnerTestAuthenticator) Authenticate(context.Context, string) error { return nil }

type ansOwnerTestMutation struct{ key string }

func (o ansOwnerTestMutation) Apply(state *MutableState) error {
	state.Set(ANSOwnerPublicKeyStateKey, o.key)
	return nil
}

type ansOwnerTestRecordLoader []Record

func (l ansOwnerTestRecordLoader) LoadRecords(context.Context, RootCID) ([]Record, error) {
	return append([]Record(nil), l...), nil
}

func TestANSOwnerBindingTransferAndAuthorization(t *testing.T) {
	ctx := context.Background()
	store, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	root := RootCID("bafybeigdyrzt5sfp7udm7hu76uh7y26nf3qj5v6j2l7n4k5m6p7q8r9s0a")
	entity, err := NewEntity(Config{
		Identity:  Identity{RootCID: root, NodeID: "node-a", PeerID: "peer-a"},
		Authority: NewAuthority("owner", nil), Initial: map[string]string{},
		Authenticator: ansOwnerTestAuthenticator{}, Persister: store, Outbox: store,
	})
	if err != nil {
		t.Fatal(err)
	}

	pub1, priv1, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "bind-owner", ActorID: "owner", Capability: "ans:owner:bind",
		ExpectedVersion: 0, Operation: BindANSOwnerKeyOperation{PublicKey: pub1},
	}); err != nil {
		t.Fatalf("bind owner: %v", err)
	}

	pub2, priv2, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := ANSOwnerTransferSigningBytes(root, 1, "transfer-owner", pub2)
	if err != nil {
		t.Fatal(err)
	}
	signature := ed25519.Sign(priv1, payload)
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "transfer-owner", ActorID: "owner", Capability: "ans:owner:transfer",
		ExpectedVersion: 1, Operation: TransferANSOwnerKeyOperation{PublicKey: pub2, Signature: signature},
	}); err != nil {
		t.Fatalf("transfer owner: %v", err)
	}

	appCID, err := store.PutBlock(ctx, []byte("immutable application bundle"))
	if err != nil {
		t.Fatal(err)
	}
	record, err := SignANSRecord(ANSRecord{
		Scope: ANSScopeGlobal, Name: "demo.app.ans", RootCID: root,
		Version: 1, EntityVersion: 2, ContentCID: appCID, UpdatedAt: time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC),
	}, priv2)
	if err != nil {
		t.Fatal(err)
	}
	authorizer, err := NewANSRecordAuthorizer(store)
	if err != nil {
		t.Fatal(err)
	}
	if err := authorizer.AuthorizeANSRecord(ctx, record); err != nil {
		t.Fatalf("new owner record should authorize: %v", err)
	}

	// ANS revision 1 is valid after transfer only when it binds to PER
	// entity version 2; PER entity version 1 must be rejected.
	backdatedRecord, err := SignANSRecord(ANSRecord{
		Scope: ANSScopeGlobal, Name: "demo.app.ans", RootCID: root,
		Version: 1, EntityVersion: 1, ContentCID: appCID, UpdatedAt: time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC),
	}, priv2)
	if err != nil {
		t.Fatal(err)
	}
	if err := authorizer.AuthorizeANSRecord(ctx, backdatedRecord); err == nil {
		t.Fatal("new owner record must not predate the ownership transfer")
	}

	// Legacy ANS records without a PER entity version remain readable in the
	// registry, but cannot authorize application serving.
	legacyRecord, err := SignANSRecord(ANSRecord{
		Scope: ANSScopeGlobal, Name: "legacy.app.ans", RootCID: root,
		Version: 1, ContentCID: appCID, UpdatedAt: time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC),
	}, priv2)
	if err != nil {
		t.Fatal(err)
	}
	if err := authorizer.AuthorizeANSRecord(ctx, legacyRecord); err == nil {
		t.Fatal("legacy record without EntityVersion must not authorize serving")
	}

	oldRecord, err := SignANSRecord(ANSRecord{
		Scope: ANSScopeGlobal, Name: "demo.app.ans", RootCID: root,
		Version: 1, EntityVersion: 1, ContentCID: appCID, UpdatedAt: time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC),
	}, priv1)
	if err != nil {
		t.Fatal(err)
	}
	if err := authorizer.AuthorizeANSRecord(ctx, oldRecord); err == nil {
		t.Fatal("previous owner record must be rejected after transfer")
	}

	history, err := store.LoadRecords(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	history[1].Evidence.PreviousHash = "detached-history"
	evidence := history[1].Evidence
	evidence.Hash = ""
	canonical, err := json.Marshal(evidence)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(canonical)
	history[1].Evidence.Hash = hex.EncodeToString(digest[:])
	detachedAuthorizer, err := NewANSRecordAuthorizer(ansOwnerTestRecordLoader(history))
	if err != nil {
		t.Fatal(err)
	}
	if err := detachedAuthorizer.AuthorizeANSRecord(ctx, record); err == nil {
		t.Fatal("authorizer must reject individually valid records with a detached evidence chain")
	}

	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "unauthorized-key-edit", ActorID: "owner", Capability: "ans:owner:transfer",
		ExpectedVersion: 2, Operation: ansOwnerTestMutation{key: "00"},
	}); err == nil {
		t.Fatal("generic transition must not replace the owner key")
	}
}

func fmtHexANS(value []byte) string { return hex.EncodeToString(value) }

func TestANSOwnerTransferRejectsWrongSignature(t *testing.T) {
	oldPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	newPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := ANSOwnerTransferSigningBytes("root", 4, "move", newPub)
	if err != nil {
		t.Fatal(err)
	}
	wrongSignature := ed25519.Sign(ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize)), payload)
	before := map[string]string{ANSOwnerPublicKeyStateKey: fmtHexANS(oldPub)}
	after := map[string]string{
		ANSOwnerPublicKeyStateKey:         fmtHexANS(newPub),
		ansOwnerTransferSignatureStateKey: fmtHexANS(wrongSignature),
	}
	err = validateANSOwnerTransition("root", 4, TransitionRequest{
		ID: "move", Capability: "ans:owner:transfer",
		Operation: TransferANSOwnerKeyOperation{PublicKey: newPub, Signature: wrongSignature},
	}, before, after)
	if err == nil {
		t.Fatal("wrong owner signature must be rejected")
	}
}


func TestANSRegistryAllowsOnlyPERAuthorizedOwnerTransfer(t *testing.T) {
	ctx := context.Background()
	store, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	root := RootCID("root-ans-registry-transfer")
	entity, err := NewEntity(Config{
		Identity:  Identity{RootCID: root, NodeID: "node-a", PeerID: "peer-a"},
		Authority: NewAuthority("owner", nil), Initial: map[string]string{},
		Authenticator: ansOwnerTestAuthenticator{}, Persister: store, Outbox: store,
	})
	if err != nil {
		t.Fatal(err)
	}
	pub1, priv1, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "bind-registry-owner", ActorID: "owner", Capability: "ans:owner:bind",
		ExpectedVersion: 0, Operation: BindANSOwnerKeyOperation{PublicKey: pub1},
	}); err != nil {
		t.Fatal(err)
	}
	authorizer, err := NewANSRecordAuthorizer(store)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := NewANSRegistryWithAuthorizer(store, authorizer)
	if err != nil {
		t.Fatal(err)
	}
	contentCID, err := ContentCID([]byte("first application"))
	if err != nil {
		t.Fatal(err)
	}
	first, err := SignANSRecord(ANSRecord{
		Scope: ANSScopeGlobal, Name: "transfer.app.ans", RootCID: root,
		Version: 1, EntityVersion: 1, ContentCID: contentCID,
		UpdatedAt: time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC),
	}, priv1)
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(ctx, first); err != nil {
		t.Fatalf("register initial owner record: %v", err)
	}

	pub2, priv2, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := ANSOwnerTransferSigningBytes(root, 1, "transfer-registry-owner", pub2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "transfer-registry-owner", ActorID: "owner", Capability: "ans:owner:transfer",
		ExpectedVersion: 1, Operation: TransferANSOwnerKeyOperation{PublicKey: pub2, Signature: ed25519.Sign(priv1, payload)},
	}); err != nil {
		t.Fatal(err)
	}
	second, err := SignANSRecord(ANSRecord{
		Scope: ANSScopeGlobal, Name: "transfer.app.ans", RootCID: root,
		Version: 2, EntityVersion: 2, ContentCID: contentCID,
		UpdatedAt: time.Date(2026, 12, 19, 0, 1, 0, 0, time.UTC),
	}, priv2)
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(ctx, second); err != nil {
		t.Fatalf("authorized owner transfer should update ANS record: %v", err)
	}

	_, attackerKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	attackerRecord, err := SignANSRecord(ANSRecord{
		Scope: ANSScopeGlobal, Name: "transfer.app.ans", RootCID: root,
		Version: 3, EntityVersion: 2, ContentCID: contentCID,
		UpdatedAt: time.Date(2026, 12, 19, 0, 2, 0, 0, time.UTC),
	}, attackerKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(ctx, attackerRecord); err == nil {
		t.Fatal("registry must reject a signed record from an unbound key")
	}
	resolved, err := registry.Resolve(ctx, ANSScopeGlobal, "", "transfer.app.ans")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Version != 2 || !ed25519.PublicKey(resolved.OwnerKey).Equal(pub2) {
		t.Fatalf("registry did not retain the transferred owner record: %+v", resolved)
	}
}
