package per

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	cid "github.com/ipfs/go-cid"
	"github.com/libp2p/go-libp2p/core/peer"
)

type testPublicContentRouter struct {
	providers  []peer.AddrInfo
	provided     int
	lookupCalls  int
	provideErr   error
}

func (r *testPublicContentRouter) Provide(ctx context.Context, key cid.Cid, announce bool) error {
	r.provided++
	return r.provideErr
}

func (r *testPublicContentRouter) FindProvidersAsync(ctx context.Context, key cid.Cid, count int) <-chan peer.AddrInfo {
	r.lookupCalls++
	out := make(chan peer.AddrInfo, len(r.providers))
	go func() {
		defer close(out)
		for _, provider := range r.providers {
			select {
			case <-ctx.Done():
				return
			case out <- provider:
			}
		}
	}()
	return out
}

func TestPublicIPFSProviderRoutingPublishesOnlyStoredPublicBlocks(t *testing.T) {
	ctx := context.Background()
	store, err := OpenIPFSStore(filepath.Join(t.TempDir(), "store"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	publicCID, err := store.PutBlock(ctx, []byte("public provider content"))
	if err != nil {
		t.Fatal(err)
	}
	privateCID, err := store.PutPrivateBlock(ctx, RootCID("root:provider-test"), "private", []byte("private provider content"))
	if err != nil {
		t.Fatal(err)
	}
	router := &testPublicContentRouter{}
	adapter, err := NewPublicIPFSProviderRouting(router, store, peer.ID("self"), 4)
	if err != nil {
		t.Fatal(err)
	}
	decodedPublic, err := cid.Decode(publicCID)
	if err != nil {
		t.Fatal(err)
	}
	if err := adapter.Provide(ctx, decodedPublic, true); err != nil {
		t.Fatal(err)
	}
	if router.provided != 1 {
		t.Fatalf("public Provide calls = %d, want 1", router.provided)
	}

	decodedPrivate, err := cid.Decode(privateCID)
	if err != nil {
		t.Fatal(err)
	}
	if err := adapter.Provide(ctx, decodedPrivate, true); err == nil {
		t.Fatal("private block was published")
	}
	if router.provided != 1 {
		t.Fatalf("private block reached router; Provide calls = %d", router.provided)
	}
	for range adapter.FindProvidersAsync(ctx, decodedPrivate, 0) {
		t.Fatal("private CID was returned from public provider routing")
	}
	if router.lookupCalls != 0 {
		t.Fatalf("private CID reached public provider lookup %d times", router.lookupCalls)
	}
}

func TestPublicIPFSProviderRoutingBoundsAndFiltersProviderRecords(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	store, err := OpenIPFSStore(filepath.Join(t.TempDir(), "store"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	contentCID, err := store.PutBlock(ctx, []byte("lookup target"))
	if err != nil {
		t.Fatal(err)
	}
	key, err := cid.Decode(contentCID)
	if err != nil {
		t.Fatal(err)
	}
	router := &testPublicContentRouter{providers: []peer.AddrInfo{
		{ID: peer.ID("self")},
		{ID: peer.ID("provider-a")},
		{ID: peer.ID("provider-a")},
		{ID: peer.ID("provider-b")},
		{ID: peer.ID("provider-c")},
	}}
	adapter, err := NewPublicIPFSProviderRouting(router, store, peer.ID("self"), 2)
	if err != nil {
		t.Fatal(err)
	}
	providers := adapter.FindProvidersAsync(ctx, key, 0)
	var got []peer.ID
	for provider := range providers {
		got = append(got, provider.ID)
	}
	if len(got) != 2 || got[0] != peer.ID("provider-a") || got[1] != peer.ID("provider-b") {
		t.Fatalf("filtered providers = %v, want [provider-a provider-b]", got)
	}
}

func TestPublicIPFSProviderRoutingRejectsUnsupportedCID(t *testing.T) {
	store, err := OpenIPFSStore(filepath.Join(t.TempDir(), "store"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	router := &testPublicContentRouter{}
	adapter, err := NewPublicIPFSProviderRouting(router, store, peer.ID("self"), 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := adapter.Provide(context.Background(), cid.Undef, true); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("Provide error = %v, want ErrInvalidConfig", err)
	}
}
