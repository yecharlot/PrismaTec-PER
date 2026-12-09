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
