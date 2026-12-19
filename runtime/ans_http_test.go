package per

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

type testANSAuthorizer struct{ err error }

func (a testANSAuthorizer) AuthorizeANSRecord(context.Context, ANSRecord) error { return a.err }

func TestANSHTTPHandlerServesOnlyAuthorizedScopedApplication(t *testing.T) {
	store, err := OpenIPFSStore(filepath.Join(t.TempDir(), "per-ipfs"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	registry, err := NewANSRegistry(store)
	if err != nil {
		t.Fatal(err)
	}
	_, privateKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	appFiles := map[string][]byte{
		"index.html":    []byte("<h1>Sales</h1>"),
		"assets/app.js": []byte("console.log('sales')"),
	}
	encoded, err := json.Marshal(appFiles)
	if err != nil {
		t.Fatal(err)
	}
	contentCID, err := store.PutBlock(context.Background(), encoded)
	if err != nil {
		t.Fatal(err)
	}
	record, err := SignANSRecord(ANSRecord{
		Scope: ANSScopeLocal, NetworkID: "warehouse-lan", Name: "sales.app.ans",
		RootCID: "root-sales", Version: 1, ContentCID: contentCID,
		OwnerKey:  privateKey.Public().(ed25519.PublicKey),
		UpdatedAt: testANSRecordTime(),
	}, privateKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(context.Background(), record); err != nil {
		t.Fatal(err)
	}
	handler, err := NewANSHTTPHandler(registry, store, testANSAuthorizer{}, ANSScopeLocal, "warehouse-lan")
	if err != nil {
		t.Fatal(err)
	}

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", "/w/sales.app.ans", nil))
	if response.Code != 200 || response.Body.String() != "<h1>Sales</h1>" {
		t.Fatalf("unexpected application response: status=%d body=%q", response.Code, response.Body.String())
	}
	if response.Header().Get("X-PER-RootCID") != "root-sales" || response.Header().Get("X-PER-ANS-Version") != "1" {
		t.Fatalf("missing PER identity/version headers: %v", response.Header())
	}

	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", "/w/sales.app.ans/assets/app.js", nil))
	if response.Code != 200 || response.Body.String() != "console.log('sales')" {
		t.Fatalf("unexpected asset response: status=%d body=%q", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", "/w/sales.app.ans/../secret", nil))
	if response.Code != 404 {
		t.Fatalf("expected traversal path rejection, got %d", response.Code)
	}

	denied, err := NewANSHTTPHandler(registry, store, testANSAuthorizer{err: errors.New("not authorized")}, ANSScopeLocal, "warehouse-lan")
	if err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	denied.ServeHTTP(response, httptest.NewRequest("GET", "/w/sales.app.ans", nil))
	if response.Code != 403 {
		t.Fatalf("expected PER authorization denial, got %d", response.Code)
	}
}

func testANSRecordTime() time.Time {
	return time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
}


func TestANSHTTPHandlerWithGlobalResolver(t *testing.T) {
	store, err := OpenIPFSStore(filepath.Join(t.TempDir(), "per-ipfs"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	_, privateKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	contentCID, err := store.PutBlock(context.Background(), []byte("<h1>Global</h1>"))
	if err != nil {
		t.Fatal(err)
	}
	record, err := SignANSRecord(ANSRecord{
		Scope: ANSScopeGlobal, Name: "global.app.ans", RootCID: "root-global",
		Version: 1, ContentCID: contentCID, UpdatedAt: testANSRecordTime(),
	}, privateKey)
	if err != nil {
		t.Fatal(err)
	}

	called := false
	resolve := func(_ context.Context, scope ANSScope, networkID, name string) (ANSRecord, error) {
		called = true
		if scope != ANSScopeGlobal || networkID != "" || name != "global.app.ans" {
			t.Fatalf("unexpected resolver request: scope=%q network=%q name=%q", scope, networkID, name)
		}
		return record, nil
	}
	handler, err := NewANSHTTPHandlerWithResolver(resolve, store, testANSAuthorizer{}, ANSScopeGlobal, "")
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", "/w/global.app.ans", nil))
	if !called || response.Code != 200 || response.Body.String() != "<h1>Global</h1>" {
		t.Fatalf("global ANS handler failed: called=%v status=%d body=%q", called, response.Code, response.Body.String())
	}
	if response.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing content security header: %v", response.Header())
	}

	wrongNamespace, err := NewANSHTTPHandlerWithResolver(func(ctx context.Context, scope ANSScope, networkID, name string) (ANSRecord, error) {
		record.Scope = ANSScopeLocal
		record.NetworkID = "other-network"
		return record, nil
	}, store, testANSAuthorizer{}, ANSScopeGlobal, "")
	if err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	wrongNamespace.ServeHTTP(response, httptest.NewRequest("GET", "/w/global.app.ans", nil))
	if response.Code != 403 {
		t.Fatalf("expected cross-namespace record rejection, got %d", response.Code)
	}
}



func TestANSHTTPHandlerEnforcesRootCIDOwnerHistory(t *testing.T) {
	ctx := context.Background()
	store, err := OpenIPFSStore(filepath.Join(t.TempDir(), "per-ipfs"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	root := RootCID("root-served-app")
	entity, err := NewEntity(Config{
		Identity: Identity{RootCID: root, NodeID: "node-serving", PeerID: "peer-serving"},
		Authority: NewAuthority("owner", nil), Initial: map[string]string{},
		Authenticator: ansOwnerTestAuthenticator{}, Persister: store, Outbox: store,
	})
	if err != nil {
		t.Fatal(err)
	}
	publicKey, privateKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "bind-serving-owner", ActorID: "owner", Capability: "ans:owner:bind",
		ExpectedVersion: 0, Operation: BindANSOwnerKeyOperation{PublicKey: publicKey},
	}); err != nil {
		t.Fatal(err)
	}

	contentCID, err := store.PutBlock(ctx, []byte("<h1>Authorized PER app</h1>"))
	if err != nil {
		t.Fatal(err)
	}
	record, err := SignANSRecord(ANSRecord{
		Scope: ANSScopeGlobal, Name: "authorized.app.ans", RootCID: root,
		Version: 1, EntityVersion: 1, ContentCID: contentCID,
		UpdatedAt: testANSRecordTime(),
	}, privateKey)
	if err != nil {
		t.Fatal(err)
	}
	authorizer, err := NewANSRecordAuthorizer(store)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := NewANSHTTPHandlerWithResolver(func(context.Context, ANSScope, string, string) (ANSRecord, error) {
		return record, nil
	}, store, authorizer, ANSScopeGlobal, "")
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest("GET", "/w/authorized.app.ans", nil))
	if response.Code != 200 || response.Body.String() != "<h1>Authorized PER app</h1>" {
		t.Fatalf("valid RootCID owner history was not served: status=%d body=%q", response.Code, response.Body.String())
	}

	unauthorized, err := SignANSRecord(ANSRecord{
		Scope: ANSScopeGlobal, Name: "unauthorized.app.ans", RootCID: root,
		Version: 1, EntityVersion: 1, ContentCID: contentCID,
		UpdatedAt: testANSRecordTime(),
	}, mustGenerateANSPrivateKey(t))
	if err != nil {
		t.Fatal(err)
	}
	denied, err := NewANSHTTPHandlerWithResolver(func(context.Context, ANSScope, string, string) (ANSRecord, error) {
		return unauthorized, nil
	}, store, authorizer, ANSScopeGlobal, "")
	if err != nil {
		t.Fatal(err)
	}
	response = httptest.NewRecorder()
	denied.ServeHTTP(response, httptest.NewRequest("GET", "/w/unauthorized.app.ans", nil))
	if response.Code != 403 {
		t.Fatalf("unbound ANS owner key should be denied, got %d", response.Code)
	}
}

func mustGenerateANSPrivateKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, privateKey, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return privateKey
}
