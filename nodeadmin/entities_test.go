package nodeadmin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

type fakeEntitySynchronizer struct {
	provided   []per.RootCID
	synced     []per.RootCID
	manifest   per.EntityManifest
	provideErr error
	syncErr    error
}

func (f *fakeEntitySynchronizer) ProvideEntity(_ context.Context, root per.RootCID) error {
	f.provided = append(f.provided, root)
	return f.provideErr
}

func (f *fakeEntitySynchronizer) SyncEntity(_ context.Context, root per.RootCID) (per.EntityManifest, error) {
	f.synced = append(f.synced, root)
	return f.manifest, f.syncErr
}

func newPersistedTestEntity(t *testing.T) (*per.IPFSStore, *per.Entity, per.EntityManifest) {
	t.Helper()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "blocks"))
	if err != nil {
		t.Fatal(err)
	}
	entity, err := RecoverControlEntity(context.Background(), store, "test-entity-peer", "test-entity-seed")
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	result, err := evaluateLispWithMemory(context.Background(), "(recordar \"test.key\" \"test.value\")", entity.Snapshot().Data())
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(context.Background(), per.TransitionRequest{
		ID: "entity-control-test-transition", ActorID: ControlActorID,
		Capability: "lispai:mutate", ExpectedVersion: 0,
		Operation: lispProposalOperation{Proposals: result.Proposals},
	}); err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	manifest, err := store.EntityManifest(context.Background(), entity.Identity().RootCID)
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	return store, entity, manifest
}

func TestHandleEntitiesInspectsLocalManifest(t *testing.T) {
	store, entity, manifest := newPersistedTestEntity(t)
	defer store.Close()
	server := &Server{cfg: Config{Store: store, StorageMode: "pebble"}}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/entities/"+string(entity.Identity().RootCID), nil)
	response := httptest.NewRecorder()
	server.handleEntities(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var got map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["root_cid"] != string(manifest.RootCID) || got["head_commit_cid"] != manifest.HeadCommitCID || got["version"] != float64(manifest.Version) {
		t.Fatalf("unexpected manifest response: %#v", got)
	}
	if got["storage_scope"] != "node_local" {
		t.Fatalf("storage scope=%v", got["storage_scope"])
	}
}

func TestHandleEntitiesPublishesAndRecoversThroughInjectedSynchronizer(t *testing.T) {
	store, entity, manifest := newPersistedTestEntity(t)
	defer store.Close()
	fake := &fakeEntitySynchronizer{manifest: manifest}
	server := &Server{cfg: Config{Store: store, EntitySync: fake}}
	root := string(entity.Identity().RootCID)

	provide := httptest.NewRequest(http.MethodPost, "/api/v1/entities/"+root+"/provide", nil)
	provided := httptest.NewRecorder()
	server.handleEntities(provided, provide)
	if provided.Code != http.StatusOK {
		t.Fatalf("provide status=%d body=%s", provided.Code, provided.Body.String())
	}
	if len(fake.provided) != 1 || fake.provided[0] != entity.Identity().RootCID {
		t.Fatalf("provided roots=%v", fake.provided)
	}

	syncRequest := httptest.NewRequest(http.MethodPost, "/api/v1/entities/"+root+"/sync", nil)
	synced := httptest.NewRecorder()
	server.handleEntities(synced, syncRequest)
	if synced.Code != http.StatusOK {
		t.Fatalf("sync status=%d body=%s", synced.Code, synced.Body.String())
	}
	if len(fake.synced) != 1 || fake.synced[0] != entity.Identity().RootCID {
		t.Fatalf("synced roots=%v", fake.synced)
	}
	var got map[string]any
	if err := json.Unmarshal(synced.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["recovered"] != true || got["atomic_install"] != true || got["operation"] != "recovered" {
		t.Fatalf("recovery response does not report atomic install: %#v", got)
	}
}

func TestHandleEntitiesRecoveryRequiresConfiguredSynchronizer(t *testing.T) {
	store, entity, _ := newPersistedTestEntity(t)
	defer store.Close()
	server := &Server{cfg: Config{Store: store}}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/entities/"+string(entity.Identity().RootCID)+"/sync", nil)
	response := httptest.NewRecorder()
	server.handleEntities(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestEntityRootArgumentRequiresNonEmptyBoundedRoot(t *testing.T) {
	for _, raw := range []string{"{}", "{\"root_cid\":\"\"}", "{\"root_cid\":\" \"}"} {
		if _, err := entityRootArgument(map[string]json.RawMessage{"root_cid": json.RawMessage(raw)}); err == nil {
			t.Errorf("invalid root argument %s accepted", raw)
		}
	}
	root, err := entityRootArgument(map[string]json.RawMessage{"root_cid": json.RawMessage("\"root-cid\"")})
	if err != nil || root != per.RootCID("root-cid") {
		t.Fatalf("root=%q err=%v", root, err)
	}
}
