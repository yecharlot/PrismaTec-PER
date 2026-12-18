package per

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"testing"

	datastore "github.com/ipfs/go-datastore"
	dsq "github.com/ipfs/go-datastore/query"
)

// TestCloudflareDatastoreLiveRecovery exercises the real deployed Worker and its
// SQLite Durable Object. It is opt-in so ordinary unit tests remain offline.
func TestCloudflareDatastoreLiveRecovery(t *testing.T) {
	endpoint := os.Getenv("PER_CF_INTEGRATION_ENDPOINT")
	token := os.Getenv("PER_CF_INTEGRATION_TOKEN")
	if endpoint == "" || token == "" {
		t.Skip("set PER_CF_INTEGRATION_ENDPOINT and PER_CF_INTEGRATION_TOKEN to run live Cloudflare recovery test")
	}

	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	namespace := "it-" + hex.EncodeToString(nonce[:])
	ctx := context.Background()

	remote, err := NewCloudflareDatastore(endpoint, token, namespace)
	if err != nil {
		t.Fatal(err)
	}
	store, err := openIPFSStoreWithDatastore(ctx, remote)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = store.Close()
	})

	cleanup := func() {
		t.Helper()
		results, err := remote.Query(ctx, dsq.Query{})
		if err != nil {
			t.Errorf("query integration namespace for cleanup: %v", err)
			return
		}
		entries, err := results.Rest()
		if err != nil {
			t.Errorf("read integration namespace for cleanup: %v", err)
			return
		}
		batch, err := remote.Batch(ctx)
		if err != nil {
			t.Errorf("create integration cleanup batch: %v", err)
			return
		}
		for _, entry := range entries {
			if err := batch.Delete(ctx, datastore.NewKey(entry.Key)); err != nil {
				t.Errorf("queue integration cleanup for %q: %v", entry.Key, err)
				return
			}
		}
		if err := batch.Commit(ctx); err != nil {
			t.Errorf("commit integration namespace cleanup: %v", err)
		}
	}
	t.Cleanup(cleanup)

	entity, err := NewEntity(ipfsConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	_, err = entity.RequestTransition(ctx, TransitionRequest{
		ID:              fmt.Sprintf("cloudflare-live-%s", namespace),
		ActorID:         "owner",
		Capability:      "write",
		ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "persisted-remotely")
			return nil
		}),
	})
	if err != nil {
		t.Fatalf("commit entity transition to Cloudflare SQLite: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close first Cloudflare-backed store: %v", err)
	}

	reopenedRemote, err := NewCloudflareDatastore(endpoint, token, namespace)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := openIPFSStoreWithDatastore(ctx, reopenedRemote)
	if err != nil {
		t.Fatalf("reopen Cloudflare-backed IPFS store: %v", err)
	}
	defer reopened.Close()

	recovered, err := RecoverEntity(ctx, ipfsConfig(reopened))
	if err != nil {
		t.Fatalf("recover entity from Cloudflare SQLite: %v", err)
	}
	if got := recovered.Snapshot().Version; got != 1 {
		t.Fatalf("recovered version=%d, want 1", got)
	}
	if got, _ := recovered.Snapshot().Value("counter"); got != "persisted-remotely" {
		t.Fatalf("recovered counter=%q, want persisted-remotely", got)
	}
	if got := len(recovered.History()); got != 1 {
		t.Fatalf("recovered history=%d, want 1", got)
	}
}
