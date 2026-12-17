package per

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path"
	"sync"
	"testing"
	"time"

	datastore "github.com/ipfs/go-datastore"
	dsq "github.com/ipfs/go-datastore/query"
)

type cloudflareTestServer struct {
	mu     sync.Mutex
	values map[string][]byte
}

func newCloudflareTestServer() *httptest.Server {
	state := &cloudflareTestServer{values: make(map[string][]byte)}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, "unauthorized", 401)
			return
		}
		route := path.Base(r.URL.Path)
		state.mu.Lock()
		defer state.mu.Unlock()
		switch {
		case r.Method == http.MethodGet && route == "get":
			key := r.URL.Query().Get("key")
			v, ok := state.values[key]
			if !ok {
				http.Error(w, "not found", 404)
				return
			}
			_ = json.NewEncoder(w).Encode(cloudflareKVResponse{Value: v})
		case r.Method == http.MethodGet && route == "get-public":
			cid := r.URL.Query().Get("cid")
			if _, ok := state.values[privateBlockKey(cid).String()]; ok {
				http.Error(w, "private", 403)
				return
			}
			v, ok := state.values[blockKey(cid).String()]
			if !ok {
				http.Error(w, "not found", 404)
				return
			}
			_ = json.NewEncoder(w).Encode(cloudflareKVResponse{Value: v})
		case r.Method == http.MethodGet && route == "query":
			prefix := r.URL.Query().Get("prefix")
			out := cloudflareKVResponse{}
			for k, v := range state.values {
				if len(k) > len(prefix) && k[:len(prefix)] == prefix {
					out.Entries = append(out.Entries, cloudflareKVEntry{Key: k, Value: v})
				}
			}
			_ = json.NewEncoder(w).Encode(out)
		case r.Method == http.MethodPost && route == "batch":
			var req cloudflareKVRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, "bad request", 400)
				return
			}
			for _, check := range req.Checks {
				v, exists := state.values[check.Key]
				if exists != check.Exists || (exists && string(v) != string(check.Value)) {
					http.Error(w, "conflict", 409)
					return
				}
			}
			next := make(map[string][]byte, len(state.values))
			for k, v := range state.values {
				next[k] = append([]byte(nil), v...)
			}
			for _, op := range req.Operations {
				if op.Type == "delete" {
					delete(next, op.Key)
				} else if op.Type == "put" {
					next[op.Key] = append([]byte(nil), op.Value...)
				} else {
					http.Error(w, "bad operation", 400)
					return
				}
			}
			state.values = next
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestCloudflareDatastoreAtomicBatchAndConditionalCommit(t *testing.T) {
	server := newCloudflareTestServer()
	defer server.Close()
	ds, err := NewCloudflareDatastore(server.URL, "test-token", "test")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	batch, err := ds.Batch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = batch.Put(ctx, datastore.NewKey("/per/a"), []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err = batch.Put(ctx, datastore.NewKey("/per/b"), []byte("two")); err != nil {
		t.Fatal(err)
	}
	conditional := batch.(interface {
		CommitIf(context.Context, []cloudflareKVCondition) error
	})
	if err = conditional.CommitIf(ctx, []cloudflareKVCondition{{Key: "/per/a", Exists: false}}); err != nil {
		t.Fatal(err)
	}
	got, err := ds.Get(ctx, datastore.NewKey("/per/a"))
	if err != nil || string(got) != "one" {
		t.Fatalf("get=%q err=%v", got, err)
	}
	conflict, err := ds.Batch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = conflict.Put(ctx, datastore.NewKey("/per/c"), []byte("must-not-commit")); err != nil {
		t.Fatal(err)
	}
	conditional = conflict.(interface {
		CommitIf(context.Context, []cloudflareKVCondition) error
	})
	if err = conditional.CommitIf(ctx, []cloudflareKVCondition{{Key: "/per/a", Exists: false}}); !errors.Is(err, ErrStaleVersion) {
		t.Fatalf("conflict error=%v", err)
	}
	if _, err = ds.Get(ctx, datastore.NewKey("/per/c")); !errors.Is(err, datastore.ErrNotFound) {
		t.Fatalf("failed transaction leaked write: %v", err)
	}
	results, err := ds.Query(ctx, dsq.Query{Prefix: "/per"})
	if err != nil {
		t.Fatal(err)
	}
	entries, err := results.Rest()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("query returned %d entries, want 2", len(entries))
	}
}

func TestCloudflarePersistenceUsesPERRecoveryAndPrivacyPolicy(t *testing.T) {
	server := newCloudflareTestServer()
	defer server.Close()
	ctx := context.Background()
	remote, err := NewCloudflareDatastore(server.URL, "test-token", "entity")
	if err != nil {
		t.Fatal(err)
	}
	native, err := openIPFSStoreWithDatastore(ctx, remote)
	if err != nil {
		t.Fatal(err)
	}
	store := &CloudflarePersistenceStore{IPFSStore: native, remote: remote}
	if err := validatePersistenceCapabilities(store.Capabilities()); err != nil {
		t.Fatal(err)
	}
	entity, err := NewEntity(ipfsConfig(native))
	if err != nil {
		t.Fatal(err)
	}
	_, err = entity.RequestTransition(ctx, TransitionRequest{ID: "cloudflare-transition", ActorID: "owner", Capability: "write", ExpectedVersion: 0, Operation: testOperation(func(state *MutableState) error { state.Set("counter", "1"); return nil })})
	if err != nil {
		t.Fatal(err)
	}
	cid, err := store.PutPrivateBlock(ctx, "root:ipfs-durable", "private", []byte("ciphertext"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.GetPublicBlock(ctx, cid); !errors.Is(err, ErrPrivateBlockRequired) {
		t.Fatalf("private block leaked or wrong error: %v", err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	remote2, err := NewCloudflareDatastore(server.URL, "test-token", "entity")
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := openIPFSStoreWithDatastore(ctx, remote2)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	recovered, err := RecoverEntity(ctx, ipfsConfig(reopened))
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Snapshot().Version != 1 {
		t.Fatalf("recovered version=%d, want 1", recovered.Snapshot().Version)
	}
	if value, _ := recovered.Snapshot().Value("counter"); value != "1" {
		t.Fatalf("recovered counter=%q", value)
	}
}

func TestCloudflareConcurrentTransitionsCannotOverwriteEntityHead(t *testing.T) {
	server := newCloudflareTestServer()
	defer server.Close()
	ctx := context.Background()
	open := func() *IPFSStore {
		remote, err := NewCloudflareDatastore(server.URL, "test-token", "race")
		if err != nil {
			t.Fatal(err)
		}
		store, err := openIPFSStoreWithDatastore(ctx, remote)
		if err != nil {
			t.Fatal(err)
		}
		return store
	}
	firstStore, secondStore := open(), open()
	defer firstStore.Close()
	defer secondStore.Close()
	first, err := NewEntity(ipfsConfig(firstStore))
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewEntity(ipfsConfig(secondStore))
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for i, e := range []*Entity{first, second} {
		wg.Add(1)
		go func(i int, e *Entity) {
			defer wg.Done()
			<-start
			_, err := e.RequestTransition(ctx, TransitionRequest{ID: []string{"race-a", "race-b"}[i], ActorID: "owner", Capability: "write", ExpectedVersion: 0, Operation: testOperation(func(s *MutableState) error { s.Set("winner", []string{"a", "b"}[i]); return nil })})
			errs <- err
		}(i, e)
	}
	close(start)
	wg.Wait()
	close(errs)
	successes, stale := 0, 0
	for err := range errs {
		if err == nil {
			successes++
		} else if errors.Is(err, ErrStaleVersion) {
			stale++
		} else {
			t.Fatalf("unexpected transition error: %v", err)
		}
	}
	if successes != 1 || stale != 1 {
		t.Fatalf("successes=%d stale=%d, want one each", successes, stale)
	}
	remote, err := NewCloudflareDatastore(server.URL, "test-token", "race")
	if err != nil {
		t.Fatal(err)
	}
	recoveredStore, err := openIPFSStoreWithDatastore(ctx, remote)
	if err != nil {
		t.Fatal(err)
	}
	defer recoveredStore.Close()
	recovered, err := RecoverEntity(ctx, ipfsConfig(recoveredStore))
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Snapshot().Version != 1 || len(recovered.History()) != 1 {
		t.Fatalf("recovered version/history=%d/%d, want 1/1", recovered.Snapshot().Version, len(recovered.History()))
	}
}

func TestCloudflareProviderRegistryOpensCompletePERStore(t *testing.T) {
	server := newCloudflareTestServer()
	defer server.Close()
	registry := NewDefaultPersistenceRegistry()
	store, err := registry.Open(context.Background(), PersistenceConfig{Provider: "cloudflare-do", Endpoint: server.URL, Token: "test-token", Options: map[string]string{"namespace": "registry"}})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := validatePersistenceCapabilities(store.Capabilities()); err != nil {
		t.Fatal(err)
	}
	cid, err := store.PutPrivateBlock(context.Background(), "root:registry", "private", []byte("sealed"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetPublicBlock(context.Background(), cid); !errors.Is(err, ErrPrivateBlockRequired) {
		t.Fatalf("private block read error=%v", err)
	}
}

func TestCloudflarePrivateScopeIsImmutableAndOutboxLeaseIsExclusive(t *testing.T) {
	server := newCloudflareTestServer()
	defer server.Close()
	ctx := context.Background()
	open := func(namespace string) *CloudflarePersistenceStore {
		remote, err := NewCloudflareDatastore(server.URL, "test-token", namespace)
		if err != nil {
			t.Fatal(err)
		}
		native, err := openIPFSStoreWithDatastore(ctx, remote)
		if err != nil {
			t.Fatal(err)
		}
		return &CloudflarePersistenceStore{IPFSStore: native, remote: remote}
	}
	first, second := open("lease"), open("lease")
	defer first.Close()
	defer second.Close()
	entity, err := NewEntity(ipfsConfig(first.IPFSStore))
	if err != nil {
		t.Fatal(err)
	}
	_, err = entity.RequestTransition(ctx, TransitionRequest{ID: "lease-transition", ActorID: "owner", Capability: "write", ExpectedVersion: 0, Operation: testOperation(func(s *MutableState) error { s.Set("x", "1"); return nil })})
	if err != nil {
		t.Fatal(err)
	}
	type claimResult struct {
		messages []OutboxMessage
		err      error
	}
	start := make(chan struct{})
	results := make(chan claimResult, 2)
	var wg sync.WaitGroup
	for i, store := range []*CloudflarePersistenceStore{first, second} {
		wg.Add(1)
		go func(i int, store *CloudflarePersistenceStore) {
			defer wg.Done()
			<-start
			messages, err := store.Claim(ctx, []string{"worker-a", "worker-b"}[i], 1, time.Minute)
			results <- claimResult{messages: messages, err: err}
		}(i, store)
	}
	close(start)
	wg.Wait()
	close(results)
	total := 0
	for result := range results {
		if result.err != nil && !errors.Is(result.err, ErrStaleVersion) {
			t.Fatalf("claim error=%v", result.err)
		}
		total += len(result.messages)
	}
	if total != 1 {
		t.Fatalf("total claims=%d, want exactly one", total)
	}
	cid, err := first.PutPrivateBlock(ctx, "root:scope-a", "private", []byte("same-ciphertext"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = first.PutPrivateBlock(ctx, "root:scope-b", "private", []byte("same-ciphertext")); !errors.Is(err, ErrPrivateContentAccessDenied) {
		t.Fatalf("private scope replacement error=%v", err)
	}
	if _, err = first.GetPublicBlock(ctx, cid); !errors.Is(err, ErrPrivateBlockRequired) {
		t.Fatalf("public read of private block error=%v", err)
	}
}

 
func TestCloudflareDatastorePersistsBlockAndDHTNamespacesAcrossReopen(t *testing.T) {
	server := newCloudflareTestServer()
	defer server.Close()
	ctx := context.Background()

	blocks, err := NewCloudflareDatastore(server.URL, "test-token", "blocks")
	if err != nil {
		t.Fatal(err)
	}
	store, err := OpenIPFSStoreWithDatastore(ctx, blocks)
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("durable PER block across container replacement")
	cid, err := store.PutBlock(ctx, content)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopenedBlocks, err := NewCloudflareDatastore(server.URL, "test-token", "blocks")
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenIPFSStoreWithDatastore(ctx, reopenedBlocks)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, err := reopened.GetBlock(ctx, cid)
	if err != nil || string(got) != string(content) {
		t.Fatalf("recovered block=%q err=%v", got, err)
	}

	dht, err := NewCloudflareDatastore(server.URL, "test-token", "dht")
	if err != nil {
		t.Fatal(err)
	}
	key := datastore.NewKey("/providers/record/example")
	if err := dht.Put(ctx, key, []byte("provider-record")); err != nil {
		t.Fatal(err)
	}
	if err := dht.Close(); err != nil {
		t.Fatal(err)
	}
	reopenedDHT, err := NewCloudflareDatastore(server.URL, "test-token", "dht")
	if err != nil {
		t.Fatal(err)
	}
	defer reopenedDHT.Close()
	value, err := reopenedDHT.Get(ctx, key)
	if err != nil || string(value) != "provider-record" {
		t.Fatalf("recovered DHT record=%q err=%v", value, err)
	}
	if _, err := reopenedDHT.Get(ctx, datastore.NewKey("/providers/record/missing")); !errors.Is(err, datastore.ErrNotFound) {
		t.Fatalf("missing DHT record error=%v", err)
	}
}
