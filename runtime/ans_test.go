package per

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func newTestANSRegistry(t *testing.T) (*ANSRegistry, ed25519.PrivateKey) {
	t.Helper()
	store, err := OpenIPFSStore(filepath.Join(t.TempDir(), "per-ipfs"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	registry, err := NewANSRegistry(store)
	if err != nil {
		t.Fatal(err)
	}
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return registry, privateKey
}

func signedTestANSRecord(t *testing.T, privateKey ed25519.PrivateKey, scope ANSScope, networkID string, version uint64, content []byte) ANSRecord {
	t.Helper()
	contentCID, err := ContentCID(content)
	if err != nil {
		t.Fatal(err)
	}
	record, err := SignANSRecord(ANSRecord{
		Scope: scope, NetworkID: networkID, Name: "sales.app.ans",
		RootCID: RootCID("root-sales"), Version: version, ContentCID: contentCID,
		Providers: []ANSProvider{{NodeID: "node-a", PeerID: "peer-a"}},
		UpdatedAt: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC),
	}, privateKey)
	if err != nil {
		t.Fatal(err)
	}
	return record
}

func TestANSLocalAndGlobalNamespacesAreIsolated(t *testing.T) {
	registry, privateKey := newTestANSRegistry(t)
	ctx := context.Background()
	localA := signedTestANSRecord(t, privateKey, ANSScopeLocal, "lan-a", 1, []byte("local app"))
	localB := signedTestANSRecord(t, privateKey, ANSScopeLocal, "lan-b", 1, []byte("other local app"))
	global := signedTestANSRecord(t, privateKey, ANSScopeGlobal, "", 1, []byte("global app"))
	for _, record := range []ANSRecord{localA, localB, global} {
		if err := registry.Register(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := registry.Resolve(ctx, ANSScopeLocal, "lan-a", "sales.app.ans"); err != nil {
		t.Fatalf("resolve local network A: %v", err)
	}
	if _, err := registry.Resolve(ctx, ANSScopeLocal, "lan-b", "sales.app.ans"); err != nil {
		t.Fatalf("resolve local network B: %v", err)
	}
	if _, err := registry.Resolve(ctx, ANSScopeGlobal, "", "sales.app.ans"); err != nil {
		t.Fatalf("resolve global name: %v", err)
	}
	if _, err := registry.Resolve(ctx, ANSScopeLocal, "lan-c", "sales.app.ans"); !errors.Is(err, ErrANSNotFound) {
		t.Fatalf("expected isolated local namespace, got %v", err)
	}
}

func TestANSRequiresOwnerSignatureAndMonotonicVersion(t *testing.T) {
	registry, privateKey := newTestANSRegistry(t)
	ctx := context.Background()
	first := signedTestANSRecord(t, privateKey, ANSScopeGlobal, "", 1, []byte("v1"))
	if err := registry.Register(ctx, first); err != nil {
		t.Fatal(err)
	}
	second := signedTestANSRecord(t, privateKey, ANSScopeGlobal, "", 2, []byte("v2"))
	if err := registry.Register(ctx, second); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(ctx, first); !errors.Is(err, ErrANSConflict) {
		t.Fatalf("expected stale version conflict, got %v", err)
	}
	tampered := second
	tampered.ContentCID = first.ContentCID
	if err := registry.Register(ctx, tampered); !errors.Is(err, ErrANSUnauthorized) {
		t.Fatalf("expected signature rejection, got %v", err)
	}
	resolved, err := registry.Resolve(ctx, ANSScopeGlobal, "", "sales.app.ans")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Version != 2 || resolved.ContentCID != second.ContentCID {
		t.Fatalf("unexpected resolved record: %+v", resolved)
	}
}

func TestANSRejectsUnscopedLocalNamesAndInvalidNames(t *testing.T) {
	registry, privateKey := newTestANSRegistry(t)
	ctx := context.Background()
	record := signedTestANSRecord(t, privateKey, ANSScopeLocal, "", 1, []byte("app"))
	if err := registry.Register(ctx, record); !errors.Is(err, ErrANSInvalidRecord) {
		t.Fatalf("expected local network scope validation, got %v", err)
	}
	record = signedTestANSRecord(t, privateKey, ANSScopeGlobal, "", 1, []byte("app"))
	record.Name = "Sales.app.ans"
	if err := registry.Register(ctx, record); !errors.Is(err, ErrANSInvalidRecord) {
		t.Fatalf("expected lowercase name validation, got %v", err)
	}
}
