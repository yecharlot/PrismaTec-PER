package per

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"
)

type memoryANSRouter struct {
	mu     sync.Mutex
	values map[string][]byte
}

func newMemoryANSRouter() *memoryANSRouter {
	return &memoryANSRouter{values: make(map[string][]byte)}
}

func (m *memoryANSRouter) PutValue(ctx context.Context, key string, value []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.values[key] = append([]byte(nil), value...)
	return nil
}

func (m *memoryANSRouter) GetValue(ctx context.Context, key string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	value, ok := m.values[key]
	if !ok {
		return nil, ErrANSNotFound
	}
	return append([]byte(nil), value...), nil
}

func TestANSGlobalDiscoveryColdStartAcceptsSignedCheckpoint(t *testing.T) {
	ctx := context.Background()
	publisherRegistry, privateKey := newTestANSRegistry(t)
	publisherRouter := newMemoryANSRouter()
	publisher, err := NewANSGlobalDiscovery(publisherRegistry, publisherRouter)
	if err != nil {
		t.Fatal(err)
	}
	record := signedTestANSRecord(t, privateKey, ANSScopeGlobal, "", 2, []byte("published v2"))
	if err := publisher.Publish(ctx, record); err != nil {
		t.Fatal(err)
	}

	// A second independent registry has no prior ANS entry or peer history.
	resolverRegistry, _ := newTestANSRegistry(t)
	resolver, err := NewANSGlobalDiscovery(resolverRegistry, publisherRouter)
	if err != nil {
		t.Fatal(err)
	}
	got, err := resolver.Resolve(ctx, "sales.app.ans")
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 2 || got.RootCID != record.RootCID || got.ContentCID != record.ContentCID {
		t.Fatalf("resolved unexpected record: %+v", got)
	}
	// The signed checkpoint is durable locally and subsequent resolution no
	// longer depends on the routing backend.
	publisherRouter.mu.Lock()
	delete(publisherRouter.values, "/ans/sales.app.ans")
	publisherRouter.mu.Unlock()
	got, err = resolver.Resolve(ctx, "sales.app.ans")
	if err != nil || got.Version != 2 {
		t.Fatalf("expected cached checkpoint, got record=%+v err=%v", got, err)
	}
}

func TestANSGlobalDiscoveryRejectsLocalScopeAndTampering(t *testing.T) {
	registry, privateKey := newTestANSRegistry(t)
	router := newMemoryANSRouter()
	discovery, err := NewANSGlobalDiscovery(registry, router)
	if err != nil {
		t.Fatal(err)
	}
	local := signedTestANSRecord(t, privateKey, ANSScopeLocal, "lan-a", 1, []byte("local"))
	if err := discovery.Publish(context.Background(), local); !errors.Is(err, ErrANSInvalidRecord) {
		t.Fatalf("expected local scope rejection, got %v", err)
	}
	global := signedTestANSRecord(t, privateKey, ANSScopeGlobal, "", 1, []byte("global"))
	global.ContentCID = local.ContentCID
	if err := discovery.Publish(context.Background(), global); !errors.Is(err, ErrANSUnauthorized) {
		t.Fatalf("expected tampered signature rejection, got %v", err)
	}
	if len(router.values) != 0 {
		t.Fatal("invalid or local record reached global routing layer")
	}
}

func TestANSGlobalDiscoveryDoesNotResurrectCachedTombstone(t *testing.T) {
	ctx := context.Background()
	registry, privateKey := newTestANSRegistry(t)
	router := newMemoryANSRouter()
	discovery, err := NewANSGlobalDiscovery(registry, router)
	if err != nil {
		t.Fatal(err)
	}
	old := signedTestANSRecord(t, privateKey, ANSScopeGlobal, "", 1, []byte("old live value"))
	if err := registry.Register(ctx, old); err != nil {
		t.Fatal(err)
	}
	tombstone, err := SignANSRecord(ANSRecord{
		Scope: ANSScopeGlobal, Name: old.Name, RootCID: old.RootCID,
		Version: 2, UpdatedAt: time.Date(2026, 12, 9, 13, 0, 0, 0, time.UTC),
		Tombstone: true,
	}, privateKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(ctx, tombstone); err != nil {
		t.Fatal(err)
	}
	// A stale live record is still present remotely.
	if err := router.PutValue(ctx, "/ans/"+old.Name, mustANSJSON(t, old)); err != nil {
		t.Fatal(err)
	}
	if _, err := discovery.Resolve(ctx, old.Name); !errors.Is(err, ErrANSNotFound) {
		t.Fatalf("expected tombstone to win over stale remote value, got %v", err)
	}
}

func TestANSGlobalDiscoveryRejectsWrongNameAndOversizedValue(t *testing.T) {
	ctx := context.Background()
	registry, privateKey := newTestANSRegistry(t)
	router := newMemoryANSRouter()
	discovery, err := NewANSGlobalDiscovery(registry, router)
	if err != nil {
		t.Fatal(err)
	}
	otherContent, err := ContentCID([]byte("other"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := SignANSRecord(ANSRecord{
		Scope: ANSScopeGlobal, Name: "other.app.ans", RootCID: RootCID("root-other"),
		Version: 1, ContentCID: otherContent,
		UpdatedAt: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC),
	}, privateKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := router.PutValue(ctx, "/ans/sales.app.ans", mustANSJSON(t, other)); err != nil {
		t.Fatal(err)
	}
	if _, err := discovery.Resolve(ctx, "sales.app.ans"); !errors.Is(err, ErrANSInvalidRecord) {
		t.Fatalf("expected mismatched name rejection, got %v", err)
	}
	if err := router.PutValue(ctx, "/ans/sales.app.ans", make([]byte, maxANSValueSize+1)); err != nil {
		t.Fatal(err)
	}
	// Use a fresh registry because the prior lookup must not have persisted.
	registry2, _ := newTestANSRegistry(t)
	discovery2, _ := NewANSGlobalDiscovery(registry2, router)
	if _, err := discovery2.Resolve(ctx, "sales.app.ans"); !errors.Is(err, ErrANSInvalidRecord) {
		t.Fatalf("expected oversized value rejection, got %v", err)
	}
}

func mustANSJSON(t *testing.T, record ANSRecord) []byte {
	t.Helper()
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

