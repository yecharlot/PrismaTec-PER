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

type testANSValueRouter struct{ values map[string][]byte }

func (r *testANSValueRouter) PutValue(_ context.Context, key string, value []byte) error {
	if r.values == nil {
		r.values = make(map[string][]byte)
	}
	r.values[key] = append([]byte(nil), value...)
	return nil
}
func (r *testANSValueRouter) GetValue(_ context.Context, key string) ([]byte, error) {
	value, ok := r.values[key]
	if !ok {
		return nil, per.ErrANSNotFound
	}
	return append([]byte(nil), value...), nil
}

func TestANSGlobalAdminPublishAndResolve(t *testing.T) {
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "blocks"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	registry, err := per.NewANSRegistry(store)
	if err != nil {
		t.Fatal(err)
	}
	router := &testANSValueRouter{}
	global, err := per.NewANSGlobalDiscovery(registry, router)
	if err != nil {
		t.Fatal(err)
	}
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	contentCID, err := per.ContentCID([]byte("PER app"))
	if err != nil {
		t.Fatal(err)
	}
	record, err := per.SignANSRecord(per.ANSRecord{
		Scope: per.ANSScopeGlobal, Name: "global.app.ans", RootCID: per.RootCID("root-global"),
		Version: 1, ContentCID: contentCID, UpdatedAt: time.Now().UTC(),
	}, privateKey)
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{cfg: Config{ANSRegistry: registry, ANSGlobal: global}}
	body, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	publishReq := httptest.NewRequest(http.MethodPost, "/api/v1/ans/global/publish", bytes.NewReader(body))
	publishRes := httptest.NewRecorder()
	server.handleANS(publishRes, publishReq)
	if publishRes.Code != http.StatusOK {
		t.Fatalf("publish status=%d body=%s", publishRes.Code, publishRes.Body.String())
	}

	resolveReq := httptest.NewRequest(http.MethodGet, "/api/v1/ans/global/global.app.ans", nil)
	resolveRes := httptest.NewRecorder()
	server.handleANS(resolveRes, resolveReq)
	if resolveRes.Code != http.StatusOK {
		t.Fatalf("resolve status=%d body=%s", resolveRes.Code, resolveRes.Body.String())
	}
	var got per.ANSRecord
	if err := json.Unmarshal(resolveRes.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Name != record.Name || got.RootCID != record.RootCID || got.Version != record.Version {
		t.Fatalf("unexpected resolved global record: %+v", got)
	}
}

func TestANSGlobalAdminUnavailableWithoutRouter(t *testing.T) {
	server := &Server{cfg: Config{}}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/ans/global/missing.app.ans", nil)
	response := httptest.NewRecorder()
	server.handleANS(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when global routing is disabled, got %d", response.Code)
	}
}
