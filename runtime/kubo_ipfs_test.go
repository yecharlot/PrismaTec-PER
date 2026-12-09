package per

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestKuboIPFSClientPutPinGetAndVerify(t *testing.T) {
	content := []byte("global IPFS content")
	contentCID, err := ContentCID(content)
	if err != nil {
		t.Fatal(err)
	}
	pinned := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v0/block/put":
			if r.URL.Query().Get("cid-codec") != "raw" ||
				r.URL.Query().Get("mhtype") != "sha2-256" ||
				r.URL.Query().Get("pin") != "true" {
				t.Errorf("unexpected block/put parameters: %s", r.URL.RawQuery)
			}
			mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || mediaType != "multipart/form-data" {
				t.Errorf("invalid multipart request: %v %v", mediaType, err)
				http.Error(w, "bad multipart", 400)
				return
			}
			reader := multipart.NewReader(r.Body, params["boundary"])
			part, err := reader.NextPart()
			if err != nil {
				t.Error(err)
				http.Error(w, "missing block", 400)
				return
			}
			received, _ := io.ReadAll(part)
			if !bytes.Equal(received, content) {
				t.Errorf("wrong block bytes: %q", received)
			}
			pinned = true
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"Key": contentCID, "Size": len(content)})
		case "/api/v0/block/get":
			if r.URL.Query().Get("arg") != contentCID {
				t.Errorf("unexpected block/get CID: %s", r.URL.RawQuery)
			}
			_, _ = w.Write(content)
		case "/api/v0/pin/add":
			if r.URL.Query().Get("arg") != contentCID || r.URL.Query().Get("recursive") != "false" {
				t.Errorf("unexpected pin/add parameters: %s", r.URL.RawQuery)
			}
			pinned = true
			_, _ = w.Write([]byte("{}"))
		case "/api/v0/pin/ls":
			if !pinned {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("{\"Message\":\"path not pinned\"}"))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"Keys": map[string]interface{}{contentCID: map[string]string{"Type": "direct"}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client, err := NewKuboIPFSClient(KuboConfig{APIURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := client.PutAndPinBlock(ctx, contentCID, content); err != nil {
		t.Fatal(err)
	}
	if err := client.VerifyPinnedBlock(ctx, contentCID); err != nil {
		t.Fatal(err)
	}
	fetched, err := client.GetBlock(ctx, contentCID)
	if err != nil || !bytes.Equal(fetched, content) {
		t.Fatalf("GetBlock: bytes=%q err=%v", fetched, err)
	}
}

func TestKuboIPFSClientRejectsUnsafeRPCURLAndCIDMismatch(t *testing.T) {
	if _, err := NewKuboIPFSClient(KuboConfig{APIURL: "http://8.8.8.8:5001"}); err == nil {
		t.Fatal("expected non-loopback HTTP RPC to be rejected")
	}
	if _, err := NewKuboIPFSClient(KuboConfig{APIURL: "https://kubo.example:5001"}); err == nil {
		t.Fatal("expected remote HTTPS RPC without bearer token to be rejected")
	}
	client, err := NewKuboIPFSClient(KuboConfig{APIURL: "http://127.0.0.1:5001"})
	if err != nil {
		t.Fatal(err)
	}
	actual, err := ContentCID([]byte("right bytes"))
	if err != nil {
		t.Fatal(err)
	}
	if err := client.PutAndPinBlock(context.Background(), actual, []byte("wrong bytes")); err == nil {
		t.Fatal("expected CID mismatch rejection before RPC")
	}
}

type testRetentionAuthorizer struct{ denied map[NodeID]bool }

func (a testRetentionAuthorizer) AuthorizeRetentionReceipt(_ context.Context, receipt RetentionReceipt) error {
	if a.denied[receipt.NodeID] {
		return ErrANSUnauthorized
	}
	return nil
}

func TestRetentionReceiptsRequireDistinctAuthorizedNodes(t *testing.T) {
	contentCID, err := ContentCID([]byte("replicated block"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 9, 13, 0, 0, 0, time.UTC)
	receipts := make([]RetentionReceipt, 0, 2)
	for _, identity := range []struct {
		node NodeID
		peer PeerID
	}{
		{node: "node-a", peer: "peer-a"},
		{node: "node-b", peer: "peer-b"},
	} {
		_, privateKey, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		receipt, err := SignRetentionReceipt(contentCID, identity.node, identity.peer, now, privateKey)
		if err != nil {
			t.Fatal(err)
		}
		if err := VerifyRetentionReceipt(receipt); err != nil {
			t.Fatal(err)
		}
		receipts = append(receipts, receipt)
	}
	policy := RetentionPolicy{MinimumReplicas: 2, DistinctNodeIDs: true, DistinctPeerIDs: true}
	if err := ValidateRetentionSet(context.Background(), contentCID, receipts, policy, testRetentionAuthorizer{}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateRetentionSet(context.Background(), contentCID, receipts[:1], policy, testRetentionAuthorizer{}); err == nil {
		t.Fatal("expected minimum replica threshold failure")
	}
	duplicate := []RetentionReceipt{receipts[0], receipts[0]}
	if err := ValidateRetentionSet(context.Background(), contentCID, duplicate, policy, testRetentionAuthorizer{}); err == nil {
		t.Fatal("duplicate node/peer must not count as two replicas")
	}
	tampered := receipts[0]
	tampered.ContentCID = strings.Repeat("a", len(contentCID))
	if VerifyRetentionReceipt(tampered) == nil {
		t.Fatal("tampered receipt was accepted")
	}
	if err := ValidateRetentionSet(context.Background(), contentCID, receipts, policy, testRetentionAuthorizer{denied: map[NodeID]bool{"node-b": true}}); err == nil {
		t.Fatal("unauthorized node must not count toward replica threshold")
	}
}

func TestAutonomousRetentionKeepsLocalBackupSeparate(t *testing.T) {
	local, err := OpenIPFSStore(filepath.Join(t.TempDir(), "local-backup"))
	if err != nil {
		t.Fatal(err)
	}
	defer local.Close()
	content := []byte("local backup remains independent")
	contentCID, err := local.PutBlock(context.Background(), content)
	if err != nil {
		t.Fatal(err)
	}
	global := &testGlobalIPFS{blocks: make(map[string][]byte), pins: make(map[string]bool)}
	retention, err := NewAutonomousRetention(local, global)
	if err != nil {
		t.Fatal(err)
	}
	if err := retention.PublishLocalBlock(context.Background(), contentCID); err != nil {
		t.Fatal(err)
	}
	if !global.pins[contentCID] {
		t.Fatal("global node did not pin published content")
	}
	global.pins[contentCID] = false
	if err := retention.RetainGlobalBlock(context.Background(), contentCID); err != nil {
		t.Fatal(err)
	}
	if !global.pins[contentCID] {
		t.Fatal("retention did not restore the global pin")
	}
	if _, err := local.GetBlock(context.Background(), contentCID); err != nil {
		t.Fatalf("local backup was modified or lost: %v", err)
	}
}

type testGlobalIPFS struct {
	blocks map[string][]byte
	pins   map[string]bool
}

func (g *testGlobalIPFS) PutAndPinBlock(_ context.Context, contentCID string, content []byte) error {
	actual, err := ContentCID(content)
	if err != nil || actual != contentCID {
		return ErrCorruptRecord
	}
	g.blocks[contentCID] = append([]byte(nil), content...)
	g.pins[contentCID] = true
	return nil
}
func (g *testGlobalIPFS) GetBlock(_ context.Context, contentCID string) ([]byte, error) {
	content, ok := g.blocks[contentCID]
	if !ok {
		return nil, ErrANSNotFound
	}
	return append([]byte(nil), content...), nil
}
func (g *testGlobalIPFS) PinBlock(_ context.Context, contentCID string) error {
	if _, ok := g.blocks[contentCID]; !ok {
		return ErrANSNotFound
	}
	g.pins[contentCID] = true
	return nil
}
func (g *testGlobalIPFS) VerifyPinnedBlock(ctx context.Context, contentCID string) error {
	if !g.pins[contentCID] {
		return ErrANSNotFound
	}
	content, err := g.GetBlock(ctx, contentCID)
	if err != nil {
		return err
	}
	actual, err := ContentCID(content)
	if err != nil || actual != contentCID {
		return ErrCorruptRecord
	}
	return nil
}
