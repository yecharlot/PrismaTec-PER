package per

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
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
		cleanupRemote, err := NewCloudflareDatastore(endpoint, token, namespace)
		if err != nil {
			t.Errorf("reopen mirror integration namespace for cleanup: %v", err)
			return
		}
		defer cleanupRemote.Close()
		results, err := cleanupRemote.Query(ctx, dsq.Query{})
		if err != nil {
			t.Errorf("query integration namespace for cleanup: %v", err)
			return
		}
		entries, err := results.Rest()
		if err != nil {
			t.Errorf("read integration namespace for cleanup: %v", err)
			return
		}
		batch, err := cleanupRemote.Batch(ctx)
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

// TestCloudflareMirroredDatastoreLiveRecovery verifies that a PER entity
// committed through Cloudflare + Pebble can be recovered with a fresh Pebble
// replica using the deployed Worker as the sole authority.
func TestCloudflareMirroredDatastoreLiveRecovery(t *testing.T) {
	endpoint := os.Getenv("PER_CF_INTEGRATION_ENDPOINT")
	token := os.Getenv("PER_CF_INTEGRATION_TOKEN")
	if endpoint == "" || token == "" {
		t.Skip("set PER_CF_INTEGRATION_ENDPOINT and PER_CF_INTEGRATION_TOKEN to run live Cloudflare mirror test")
	}

	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	namespace := "mirror-it-" + hex.EncodeToString(nonce[:])
	ctx := context.Background()

	remote, err := NewCloudflareDatastore(endpoint, token, namespace)
	if err != nil {
		t.Fatal(err)
	}
	cleanup := func() {
		t.Helper()
		results, err := remote.Query(ctx, dsq.Query{})
		if err != nil {
			t.Errorf("query mirror integration namespace for cleanup: %v", err)
			return
		}
		entries, err := results.Rest()
		_ = results.Close()
		if err != nil {
			t.Errorf("read mirror integration namespace: %v", err)
			return
		}
		batch, err := remote.Batch(ctx)
		if err != nil {
			t.Errorf("create mirror integration cleanup batch: %v", err)
			return
		}
		for _, entry := range entries {
			if err := batch.Delete(ctx, datastore.NewKey(entry.Key)); err != nil {
				t.Errorf("queue mirror integration cleanup for %q: %v", entry.Key, err)
				return
			}
		}
		if err := batch.Commit(ctx); err != nil {
			t.Errorf("commit mirror integration cleanup: %v", err)
		}
	}
	t.Cleanup(cleanup)

	first, err := OpenMirroredIPFSStore(ctx, filepath.Join(t.TempDir(), "first-pebble"), remote)
	if err != nil {
		t.Fatalf("open first mirrored store: %v", err)
	}
	entity, err := NewEntity(ipfsConfig(first))
	if err != nil {
		t.Fatal(err)
	}
	_, err = entity.RequestTransition(ctx, TransitionRequest{
		ID:      fmt.Sprintf("cloudflare-mirror-live-%s", namespace),
		ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "mirrored-and-recoverable")
			return nil
		}),
	})
	if err != nil {
		t.Fatalf("commit entity transition through Cloudflare + Pebble: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close first mirrored store: %v", err)
	}

	secondRemote, err := NewCloudflareDatastore(endpoint, token, namespace)
	if err != nil {
		t.Fatal(err)
	}
	second, err := OpenMirroredIPFSStore(ctx, filepath.Join(t.TempDir(), "fresh-pebble"), secondRemote)
	if err != nil {
		t.Fatalf("open second mirrored store with fresh Pebble: %v", err)
	}
	defer second.Close()

	recovered, err := RecoverEntity(ctx, ipfsConfig(second))
	if err != nil {
		t.Fatalf("recover entity from Cloudflare into fresh Pebble replica: %v", err)
	}
	if got := recovered.Snapshot().Version; got != 1 {
		t.Fatalf("recovered version=%d, want 1", got)
	}
	if got, _ := recovered.Snapshot().Value("counter"); got != "mirrored-and-recoverable" {
		t.Fatalf("recovered counter=%q, want mirrored-and-recoverable", got)
	}
	if got := len(recovered.History()); got != 1 {
		t.Fatalf("recovered history=%d, want 1", got)
	}
}
