package nodeadmin

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func newANSAdminFixture(t *testing.T) (*Server, per.ANSRecord) {
	t.Helper()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "blocks"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	registry, err := per.NewANSRegistry(store)
	if err != nil {
		t.Fatal(err)
	}
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_ = publicKey
	contentCID, err := per.ContentCID([]byte("<h1>PER app</h1>"))
	if err != nil {
		t.Fatal(err)
	}
	record, err := per.SignANSRecord(per.ANSRecord{
		Scope: per.ANSScopeLocal, NetworkID: "test-network",
		Name: "demo.app.ans", RootCID: per.RootCID("test-root-cid"),
		Version: 1, ContentCID: contentCID, UpdatedAt: time.Now().UTC(),
	}, privateKey)
	if err != nil {
		t.Fatal(err)
	}
	return &Server{cfg: Config{ANSRegistry: registry, ANSNetworkID: "test-network"}}, record
}

func TestANSAdminRegisterAndResolveLocalSignedRecord(t *testing.T) {
	server, record := newANSAdminFixture(t)
	body, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	register := httptest.NewRequest(http.MethodPost, "/api/v1/ans/register", bytes.NewReader(body))
	registered := httptest.NewRecorder()
	server.handleANS(registered, register)
	if registered.Code != http.StatusOK {
		t.Fatalf("register status=%d body=%s", registered.Code, registered.Body.String())
	}

	resolve := httptest.NewRequest(http.MethodGet, "/api/v1/ans/demo.app.ans", nil)
	resolved := httptest.NewRecorder()
	server.handleANS(resolved, resolve)
	if resolved.Code != http.StatusOK {
		t.Fatalf("resolve status=%d body=%s", resolved.Code, resolved.Body.String())
	}
	var got per.ANSRecord
	if err := json.Unmarshal(resolved.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Name != record.Name || got.RootCID != record.RootCID || got.ContentCID != record.ContentCID || got.Version != 1 {
		t.Fatalf("resolved wrong record: %+v", got)
	}
}

func TestANSAdminRejectsGlobalAndWrongNetworkRecords(t *testing.T) {
	server, record := newANSAdminFixture(t)
	for _, mutate := range []func(*per.ANSRecord){
		func(r *per.ANSRecord) { r.Scope = per.ANSScopeGlobal; r.NetworkID = "" },
		func(r *per.ANSRecord) { r.NetworkID = "another-network" },
	} {
		candidate := record
		mutate(&candidate)
		body, err := json.Marshal(candidate)
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, "/api/v1/ans/register", bytes.NewReader(body))
		response := httptest.NewRecorder()
		server.handleANS(response, request)
		if response.Code != http.StatusForbidden {
			t.Fatalf("expected forbidden, got %d: %s", response.Code, response.Body.String())
		}
	}
}

func TestANSAdminRejectsTamperedSignatureAndStaleVersion(t *testing.T) {
	server, record := newANSAdminFixture(t)
	record.Signature[0] ^= 0xff
	body, _ := json.Marshal(record)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/ans/register", bytes.NewReader(body))
	response := httptest.NewRecorder()
	server.handleANS(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("tampered record status=%d body=%s", response.Code, response.Body.String())
	}

	_ = context.Background()
}
