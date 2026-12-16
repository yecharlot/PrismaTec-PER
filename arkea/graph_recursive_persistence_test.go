package arkea

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestPersistGraphRecursiveDecompositionCommitsAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	graph, need := graphDecompositionFixture(t)
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "recursive-graph-store"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	config := graphPersistenceConfig(store)
	config.Identity.RootCID = graph.RootCID
	entity, err := per.NewEntity(config)
	if err != nil {
		t.Fatal(err)
	}
	graphStore, err := NewPERIntellectualGraph(entity, store, "graph-owner", "arkea:graph:append")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := graphStore.Commit(ctx, GraphDelta{Objects: graph.Objects}, 0, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	plan, err := PlanGraphRecursiveDecompositions(
		ctx, graph, need, per.RootCID("root:target-organism"), 5,
		GraphRecursiveDecompositionOptions{MaxDepth: 3, MaxNodes: 16, MaxCandidatesPerNeed: 16},
	)
	if err != nil {
		t.Fatal(err)
	}

	first, err := PersistGraphRecursiveDecomposition(ctx, graphStore, plan, entity.Snapshot().Version, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if first.Event == nil || first.PersistedProposals == 0 || first.AlreadyPresent {
		t.Fatalf("recursive proposal graph event was not committed: %+v", first)
	}
	if entity.Snapshot().Version != 2 {
		t.Fatalf("PER version after graph commit = %d, want 2", entity.Snapshot().Version)
	}
	persisted, err := graphStore.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	candidates, composed, hierarchy := 0, 0, 0
	for _, object := range persisted.Objects {
		if object.Kind == GraphObjectCandidate {
			candidates++
		}
	}
	for _, relation := range persisted.Relations {
		if relation.Kind == GraphComposedFrom && relation.NonPropositional {
			composed++
		}
		if relation.Kind == GraphDecomposesInto && relation.NonPropositional {
			hierarchy++
		}
	}
	if candidates == 0 || composed < candidates*2 || hierarchy == 0 {
		t.Fatalf("proposal provenance/hierarchy graph incomplete: candidates=%d composed-from=%d hierarchy=%d", candidates, composed, hierarchy)
	}

	second, err := PersistGraphRecursiveDecomposition(ctx, graphStore, plan, entity.Snapshot().Version, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if !second.AlreadyPresent || second.Event != nil || entity.Snapshot().Version != 2 {
		t.Fatalf("repeating the same plan was not idempotent: result=%+v version=%d", second, entity.Snapshot().Version)
	}
	events, err := graphStore.Events(ctx)
	if err != nil || len(events) != 2 {
		t.Fatalf("graph events=%d err=%v", len(events), err)
	}
}

func TestPersistGraphRecursiveDecompositionRejectsSnapshotMismatch(t *testing.T) {
	ctx := context.Background()
	graph, need := graphDecompositionFixture(t)
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "recursive-graph-mismatch"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	config := graphPersistenceConfig(store)
	config.Identity.RootCID = graph.RootCID
	entity, err := per.NewEntity(config)
	if err != nil {
		t.Fatal(err)
	}
	graphStore, err := NewPERIntellectualGraph(entity, store, "graph-owner", "arkea:graph:append")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := graphStore.Commit(ctx, GraphDelta{Objects: graph.Objects}, 0, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	plan, err := PlanGraphRecursiveDecompositions(
		ctx, graph, need, per.RootCID("root:target-organism"), 5,
		GraphRecursiveDecompositionOptions{MaxDepth: 2, MaxNodes: 8, MaxCandidatesPerNeed: 8},
	)
	if err != nil {
		t.Fatal(err)
	}
	plan.Root.Proposal.ParentVersion++
	if _, err := PersistGraphRecursiveDecomposition(ctx, graphStore, plan, entity.Snapshot().Version, time.Now().UTC()); err == nil {
		t.Fatal("proposal from a different PER snapshot was persisted")
	}
	if entity.Snapshot().Version != 1 {
		t.Fatal("rejected recursive plan changed PER state")
	}
}
