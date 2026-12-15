package arkea

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const graphPersistenceRoot per.RootCID = "root:arkea-graph-persistence-test"

func graphPersistenceConfig(store *per.IPFSStore) per.Config {
	return per.Config{
		Identity:      per.Identity{RootCID: graphPersistenceRoot, NodeID: "node:graph-test", PeerID: "peer:graph-test"},
		Authority:     per.NewAuthority("graph-owner", nil),
		Authenticator: acipTestAuthenticator{},
		Persister:     store,
		Outbox:        store,
		Initial:       map[string]string{},
	}
}

func graphPersistenceObjects(t *testing.T) (GraphObject, GraphObject) {
	t.Helper()
	observation, err := NewGraphObject(graphPersistenceRoot, "observation-1", GraphObjectObservation, 1, []byte(`{"statement":"a owns b"}`), nil, []string{"evidence:1"})
	if err != nil {
		t.Fatal(err)
	}
	hypothesis, err := NewGraphObject(graphPersistenceRoot, "hypothesis-1", GraphObjectHypothesis, 1, []byte(`{"statement":"ownership is stable"}`), nil, []string{"evidence:1"})
	if err != nil {
		t.Fatal(err)
	}
	return observation, hypothesis
}

func TestPERIntellectualGraphCommitsDeltasAndRecoversAfterRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "graph-store")
	store, err := per.OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
	entity, err := per.NewEntity(graphPersistenceConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	graphStore, err := NewPERIntellectualGraph(entity, store, "graph-owner", "arkea:graph:append")
	if err != nil {
		t.Fatal(err)
	}
	observation, hypothesis := graphPersistenceObjects(t)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	first, err := graphStore.Commit(ctx, GraphDelta{Objects: []GraphObject{observation, hypothesis}}, 0, now)
	if err != nil {
		t.Fatal(err)
	}
	if first.Sequence != 1 || entity.Snapshot().Version != 1 {
		t.Fatalf("first event/version = %d/%d", first.Sequence, entity.Snapshot().Version)
	}

	truth := per.ZyrionTrue
	relation := GraphRelation{
		RootCID: graphPersistenceRoot, ID: "support-1", Kind: GraphSupports, Version: 1,
		Source: GraphObjectRef{RootCID: graphPersistenceRoot, ObjectID: observation.ID, Version: 1},
		Target: GraphObjectRef{RootCID: graphPersistenceRoot, ObjectID: hypothesis.ID, Version: 1},
		Value:  &truth,
	}
	second, err := graphStore.Commit(ctx, GraphDelta{Relations: []GraphRelation{relation}}, 1, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if second.Sequence != 2 || second.PreviousEventCID != first.EventCID || entity.Snapshot().Version != 2 {
		t.Fatalf("second event linkage/version invalid: %+v version=%d", second, entity.Snapshot().Version)
	}
	projection, err := graphStore.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(projection.Objects) != 2 || len(projection.Relations) != 1 {
		t.Fatalf("projection sizes = %d/%d", len(projection.Objects), len(projection.Relations))
	}
	events, err := graphStore.Events(ctx)
	if err != nil || len(events) != 2 {
		t.Fatalf("events=%d err=%v", len(events), err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := per.OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	recovered, err := per.RecoverEntity(ctx, graphPersistenceConfig(reopened))
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := NewPERIntellectualGraph(recovered, reopened, "graph-owner", "arkea:graph:append")
	if err != nil {
		t.Fatal(err)
	}
	recoveredGraph, err := restarted.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	before, err := projection.CanonicalJSON()
	if err != nil {
		t.Fatal(err)
	}
	after, err := recoveredGraph.CanonicalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("recovered graph differs:\n%s\n%s", before, after)
	}
	if recovered.Snapshot().Version != 2 || len(recovered.History()) != 2 {
		t.Fatalf("recovered PER version/history = %d/%d", recovered.Snapshot().Version, len(recovered.History()))
	}
}

func TestPERIntellectualGraphRejectsUnauthorizedCommit(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "graph-unauthorized"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	config := graphPersistenceConfig(store)
	config.Authority = per.NewAuthority("different-owner", nil)
	entity, err := per.NewEntity(config)
	if err != nil {
		t.Fatal(err)
	}
	graphStore, err := NewPERIntellectualGraph(entity, store, "untrusted-model", "arkea:graph:append")
	if err != nil {
		t.Fatal(err)
	}
	observation, _ := graphPersistenceObjects(t)
	if _, err := graphStore.Commit(ctx, GraphDelta{Objects: []GraphObject{observation}}, 0, time.Now().UTC()); err == nil {
		t.Fatal("unauthorized actor committed an intellectual graph event")
	}
	if entity.Snapshot().Version != 0 || len(entity.History()) != 0 {
		t.Fatal("unauthorized graph update changed committed PER state")
	}
	loaded, err := graphStore.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Objects) != 0 {
		t.Fatal("uncommitted event became visible in graph projection")
	}
}

func TestPERIntellectualGraphRejectsInvalidAndStaleDeltas(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "graph-invalid"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	entity, err := per.NewEntity(graphPersistenceConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	graphStore, err := NewPERIntellectualGraph(entity, store, "graph-owner", "arkea:graph:append")
	if err != nil {
		t.Fatal(err)
	}
	observation, hypothesis := graphPersistenceObjects(t)
	if _, err := graphStore.Commit(ctx, GraphDelta{Objects: []GraphObject{observation}}, 7, time.Now().UTC()); err == nil {
		t.Fatal("stale expected version was accepted")
	}
	if _, err := graphStore.Commit(ctx, GraphDelta{Objects: []GraphObject{observation}, Relations: []GraphRelation{{
		RootCID: graphPersistenceRoot, ID: "broken", Kind: GraphSupports, Version: 1,
		Source: GraphObjectRef{RootCID: graphPersistenceRoot, ObjectID: observation.ID, Version: 1},
		Target: GraphObjectRef{RootCID: graphPersistenceRoot, ObjectID: hypothesis.ID, Version: 1},
		Value: func() *per.ZyrionValue {
			value := per.ZyrionTrue
			return &value
		}(),
	}}}, 0, time.Now().UTC()); err == nil {
		t.Fatal("delta with unresolved local endpoint was accepted")
	}
	if entity.Snapshot().Version != 0 {
		t.Fatal("invalid graph delta changed PER state")
	}
}


func TestPERIntellectualGraphRejectsSkippedObjectVersions(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "graph-version-gap"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	entity, err := per.NewEntity(graphPersistenceConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	graphStore, err := NewPERIntellectualGraph(entity, store, "graph-owner", "arkea:graph:append")
	if err != nil {
		t.Fatal(err)
	}
	observation, _ := graphPersistenceObjects(t)
	if _, err := graphStore.Commit(ctx, GraphDelta{Objects: []GraphObject{observation}}, 0, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	skipped, err := NewGraphObject(graphPersistenceRoot, observation.ID, GraphObjectObservation, 3, []byte(`{"statement":"skipped version"}`), nil, []string{"evidence:2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := graphStore.Commit(ctx, GraphDelta{Objects: []GraphObject{skipped}}, 1, time.Now().UTC()); err == nil {
		t.Fatal("skipped immutable object version was accepted")
	}
	if entity.Snapshot().Version != 1 {
		t.Fatal("rejected version gap changed committed PER state")
	}
}
