package nodeadmin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/libp2p/go-libp2p/core/peer"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestAdminBlockExplorerUploadCatalogAndDownload(t *testing.T) {
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "admin-blocks"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	token := strings.Repeat("a", 48)
	server := &Server{cfg: Config{Store: store, AdminToken: token}}
	handler := server.Handler()

	unauthorized := httptest.NewRecorder()
	handler.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/api/v1/blocks", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized status=%d", unauthorized.Code)
	}

	upload := httptest.NewRequest(http.MethodPost, "/api/v1/blocks", strings.NewReader("PER explorer test payload"))
	upload.Header.Set("Authorization", "Bearer "+token)
	upload.Header.Set("Content-Type", "application/octet-stream")
	uploaded := httptest.NewRecorder()
	handler.ServeHTTP(uploaded, upload)
	if uploaded.Code != http.StatusCreated {
		t.Fatalf("upload status=%d body=%s", uploaded.Code, uploaded.Body.String())
	}

	var result struct {
		CID    string `json:"cid"`
		Pinned bool   `json:"pinned"`
	}
	if err := json.Unmarshal(uploaded.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.CID == "" || !result.Pinned {
		t.Fatalf("unexpected upload result: %+v", result)
	}

	list := httptest.NewRequest(http.MethodGet, "/api/v1/blocks", nil)
	list.Header.Set("Authorization", "Bearer "+token)
	listed := httptest.NewRecorder()
	handler.ServeHTTP(listed, list)
	if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), result.CID) {
		t.Fatalf("catalog status=%d body=%s", listed.Code, listed.Body.String())
	}

	get := httptest.NewRequest(http.MethodGet, "/api/v1/blocks/"+result.CID, nil)
	get.Header.Set("Authorization", "Bearer "+token)
	downloaded := httptest.NewRecorder()
	handler.ServeHTTP(downloaded, get)
	if downloaded.Code != http.StatusOK {
		t.Fatalf("download status=%d body=%s", downloaded.Code, downloaded.Body.String())
	}
	body, err := io.ReadAll(downloaded.Result().Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "PER explorer test payload" {
		t.Fatalf("downloaded=%q", body)
	}
}

type testNodeEntitySync struct {
	store *per.IPFSStore
	data  []byte
}

func (s testNodeEntitySync) ProvideEntity(context.Context, per.RootCID) error { return nil }
func (s testNodeEntitySync) SyncEntity(context.Context, per.RootCID) (per.EntityManifest, error) {
	return per.EntityManifest{}, nil
}
func (s testNodeEntitySync) FetchBlockFromPeer(ctx context.Context, id peer.ID, contentCID string) ([]byte, error) {
	if id.String() != "12D3KooWDeAXwrrvshXQjgKUQgjUQ1pgV5yyp7oZVB2V6cAX4hrq" {
		return nil, fmt.Errorf("unexpected peer id")
	}
	stored, err := s.store.PutBlock(ctx, s.data)
	if err != nil {
		return nil, err
	}
	if stored != contentCID {
		return nil, fmt.Errorf("unexpected requested CID")
	}
	return append([]byte(nil), s.data...), nil
}

func TestAdminBlockExplorerRetrievesFromExplicitPERPeer(t *testing.T) {
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "peer-blocks"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	payload := []byte("explicit PER peer transfer test")
	contentCID, err := per.ContentCID(payload)
	if err != nil {
		t.Fatal(err)
	}
	token := strings.Repeat("b", 48)
	server := &Server{cfg: Config{Store: store, AdminToken: token, EntitySync: testNodeEntitySync{store: store, data: payload}}}
	body := strings.NewReader(`{"peer_id":"12D3KooWDeAXwrrvshXQjgKUQgjUQ1pgV5yyp7oZVB2V6cAX4hrq"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/blocks/"+contentCID+"/retrieve-from-peer", body)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "explicit_per_peer_exchange") || !strings.Contains(rec.Body.String(), contentCID) {
		t.Fatalf("unexpected result: %s", rec.Body.String())
	}
	if ok, err := store.HasBlock(t.Context(), contentCID); err != nil || !ok {
		t.Fatalf("block not persisted: ok=%v err=%v", ok, err)
	}
}

func TestDataMCPToolsPutListAndGet(t *testing.T) {
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "mcp-blocks"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	server := &Server{cfg: Config{Store: store}}
	payload := []byte("MCP data tool round trip")
	encoded, err := json.Marshal(base64.StdEncoding.EncodeToString(payload))
	if err != nil {
		t.Fatal(err)
	}
	put, err := server.callNodeTool(t.Context(), "per.data.put", map[string]json.RawMessage{"content_base64": encoded})
	if err != nil {
		t.Fatal(err)
	}
	putResult := put.(map[string]any)
	contentCID, ok := putResult["cid"].(string)
	if !ok || contentCID == "" {
		t.Fatalf("invalid put result: %#v", put)
	}
	listed, err := server.callNodeTool(t.Context(), "per.data.list", map[string]json.RawMessage{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fmt.Sprint(listed), contentCID) {
		t.Fatalf("catalog omitted CID %s: %#v", contentCID, listed)
	}
	cidJSON, _ := json.Marshal(contentCID)
	got, err := server.callNodeTool(t.Context(), "per.data.get", map[string]json.RawMessage{"cid": cidJSON})
	if err != nil {
		t.Fatal(err)
	}
	getResult := got.(map[string]any)
	decoded, err := base64.StdEncoding.DecodeString(getResult["content_base64"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if string(decoded) != string(payload) {
		t.Fatalf("MCP get=%q, want %q", decoded, payload)
	}
}

func TestDataMCPToolsRejectEmptyAndOversizedPayloads(t *testing.T) {
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "mcp-limits"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	server := &Server{cfg: Config{Store: store}}

	empty, _ := json.Marshal("")
	if _, err := server.callNodeTool(t.Context(), "per.data.put", map[string]json.RawMessage{"content_base64": empty}); err == nil {
		t.Fatal("empty MCP block was accepted")
	}

	oversized := strings.Repeat("A", base64.StdEncoding.EncodedLen(maxAdminBlockBytes)+1)
	encoded, _ := json.Marshal(oversized)
	if _, err := server.callNodeTool(t.Context(), "per.data.put", map[string]json.RawMessage{"content_base64": encoded}); err == nil {
		t.Fatal("oversized MCP payload was accepted")
	}
}

func TestBlockStorageScopeReflectsConfiguredBackend(t *testing.T) {
	tests := []struct {
		mode string
		want string
	}{
		{mode: "pebble", want: "node_local"},
		{mode: "cloudflare", want: "shared_backend"},
		{mode: "mirror", want: "local_and_shared_backend"},
		{mode: "", want: "node_local"},
	}
	for _, test := range tests {
		server := &Server{cfg: Config{StorageMode: test.mode}}
		if got := server.blockStorageScope(); got != test.want {
			t.Errorf("mode %q: scope=%q, want %q", test.mode, got, test.want)
		}
	}
}
