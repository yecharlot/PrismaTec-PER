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

func TestPersistGraphCompositionAssessmentCommitsAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	graph, need := graphDecompositionFixture(t)
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "composition-assessment-store"))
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
		GraphRecursiveDecompositionOptions{MaxDepth: 1, MaxNodes: 8, MaxCandidatesPerNeed: 8},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := PersistGraphRecursiveDecomposition(ctx, graphStore, plan, entity.Snapshot().Version, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	contracts := graphCompositionContractsForPlan(t, plan)
	contract := contracts[plan.Root.Need.ID]
	first, err := PersistGraphCompositionAssessment(
		ctx, graphStore, *plan.Root.Proposal, contract, entity.Snapshot().Version, time.Now().UTC(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if first.Event == nil || first.AlreadyPresent || first.Assessment.Value != per.ZyrionTrue {
		t.Fatalf("composition assessment was not committed: %+v", first)
	}
	if entity.Snapshot().Version != 3 {
		t.Fatalf("PER version after composition assessment = %d, want 3", entity.Snapshot().Version)
	}
	reordered := contract
	reordered.Components = append([]GraphCompositionComponent(nil), contract.Components...)
	reordered.Components[0], reordered.Components[1] = reordered.Components[1], reordered.Components[0]
	reordered.Bindings = append([]GraphCompositionBinding(nil), contract.Bindings...)
	for left, right := 0, len(reordered.Bindings)-1; left < right; left, right = left+1, right-1 {
		reordered.Bindings[left], reordered.Bindings[right] = reordered.Bindings[right], reordered.Bindings[left]
	}
	reordered.RequiredConstraintIDs = append([]string(nil), contract.RequiredConstraintIDs...)
	reordered.PreservedConstraintIDs = append([]string(nil), contract.PreservedConstraintIDs...)
	for left, right := 0, len(reordered.RequiredConstraintIDs)-1; left < right; left, right = left+1, right-1 {
		reordered.RequiredConstraintIDs[left], reordered.RequiredConstraintIDs[right] = reordered.RequiredConstraintIDs[right], reordered.RequiredConstraintIDs[left]
	}
	for left, right := 0, len(reordered.PreservedConstraintIDs)-1; left < right; left, right = left+1, right-1 {
		reordered.PreservedConstraintIDs[left], reordered.PreservedConstraintIDs[right] = reordered.PreservedConstraintIDs[right], reordered.PreservedConstraintIDs[left]
	}
	second, err := PersistGraphCompositionAssessment(
		ctx, graphStore, *plan.Root.Proposal, reordered, entity.Snapshot().Version, time.Now().UTC(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if !second.AlreadyPresent || second.Event != nil || second.ValidationID != first.ValidationID {
		t.Fatalf("composition assessment retry was not idempotent: first=%+v second=%+v", first, second)
	}
	persisted, err := graphStore.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	foundValidation, foundRelation := false, false
	for _, object := range persisted.Objects {
		if object.ID == first.ValidationID && object.Kind == GraphObjectValidation {
			foundValidation = true
		}
	}
	for _, relation := range persisted.Relations {
		if relation.ID == first.ValidationID+":assesses" && relation.Kind == GraphAssessedBy {
			foundRelation = true
		}
	}
	if !foundValidation || !foundRelation {
		t.Fatalf("persisted composition assessment missing from graph: validation=%v relation=%v", foundValidation, foundRelation)
	}
}

func TestPersistGraphRecursiveDecompositionRejectsForgedSourceDescriptor(t *testing.T) {
	ctx := context.Background()
	graph, need := graphDecompositionFixture(t)
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "recursive-graph-source-mismatch"))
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
		GraphRecursiveDecompositionOptions{MaxDepth: 1, MaxNodes: 8, MaxCandidatesPerNeed: 8},
	)
	if err != nil {
		t.Fatal(err)
	}
	plan.Root.Proposal.Components[0].SourceAbstraction.Label = "forged-source-descriptor"
	if _, err := PersistGraphRecursiveDecomposition(ctx, graphStore, plan, entity.Snapshot().Version, time.Now().UTC()); err == nil {
		t.Fatal("proposal with a forged source abstraction descriptor was persisted")
	}
	if entity.Snapshot().Version != 1 {
		t.Fatal("rejected forged proposal changed PER state")
	}
}

func TestEqualGraphRelationsComparesAllImmutableFields(t *testing.T) {
	value := per.ZyrionTrue
	base := GraphRelation{
		RootCID: "root:test", ID: "relation:test", Kind: GraphComposedFrom, Version: 1,
		Source:       GraphObjectRef{RootCID: "root:test", ObjectID: "source", Version: 1},
		Target:       GraphObjectRef{RootCID: "root:test", ObjectID: "target", Version: 1},
		Value:        &value,
		Scope:        []string{"scope-a", "scope-b"},
		Provenance:   []GraphObjectRef{{RootCID: "root:test", ObjectID: "origin", Version: 1}},
		EvidenceCIDs: []string{"cid-a", "cid-b"},
	}
	reordered := base
	reordered.Scope = []string{"scope-b", "scope-a"}
	reordered.EvidenceCIDs = []string{"cid-b", "cid-a"}
	if !equalGraphRelations(base, reordered) {
		t.Fatal("set-like ordering should not change relation equality")
	}
	mutations := []func(*GraphRelation){
		func(r *GraphRelation) { r.NonPropositional = true; r.Value = nil },
		func(r *GraphRelation) { r.EvidenceCIDs = []string{"cid-a"} },
		func(r *GraphRelation) { r.Scope = []string{"scope-a"} },
		func(r *GraphRelation) { r.Provenance = nil },
		func(r *GraphRelation) { r.Target.ObjectID = "different-target" },
		func(r *GraphRelation) { r.RootCID = "root:other" },
	}
	for i, mutate := range mutations {
		changed := base
		changed.Value = &value
		mutate(&changed)
		if equalGraphRelations(base, changed) {
			t.Fatalf("mutation %d was ignored by complete relation comparison", i)
		}
	}
}

func TestRecursiveCompositionGraphSurvivesPERProcessRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "recursive-composition-restart")
	graph, need := graphDecompositionFixture(t)
	store, err := per.OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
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
		GraphRecursiveDecompositionOptions{MaxDepth: 1, MaxNodes: 8, MaxCandidatesPerNeed: 8},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := PersistGraphRecursiveDecomposition(ctx, graphStore, plan, entity.Snapshot().Version, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	contracts := graphCompositionContractsForPlan(t, plan)
	contract := contracts[plan.Root.Need.ID]
	assessment, err := PersistGraphCompositionAssessment(
		ctx, graphStore, *plan.Root.Proposal, contract, entity.Snapshot().Version, time.Now().UTC(),
	)
	if err != nil {
		t.Fatal(err)
	}
	if assessment.Assessment.Value != per.ZyrionTrue || entity.Snapshot().Version != 3 {
		t.Fatalf("pre-restart state was not fully committed: assessment=%+v version=%d", assessment, entity.Snapshot().Version)
	}
	before, err := graphStore.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	beforeJSON, err := before.CanonicalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := per.OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	recoveryConfig := graphPersistenceConfig(reopened)
	recoveryConfig.Identity.RootCID = graph.RootCID
	recovered, err := per.RecoverEntity(ctx, recoveryConfig)
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := NewPERIntellectualGraph(recovered, reopened, "graph-owner", "arkea:graph:append")
	if err != nil {
		t.Fatal(err)
	}
	after, err := restarted.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	afterJSON, err := after.CanonicalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if string(beforeJSON) != string(afterJSON) {
		t.Fatalf("recursive composition graph changed across restart")
	}
	if recovered.Snapshot().Version != 3 || len(recovered.History()) != 3 {
		t.Fatalf("recovered PER version/history=%d/%d, want 3/3", recovered.Snapshot().Version, len(recovered.History()))
	}
	foundValidation := false
	for _, object := range after.Objects {
		if object.ID == assessment.ValidationID && object.Kind == GraphObjectValidation {
			foundValidation = true
		}
	}
	if !foundValidation {
		t.Fatal("recovered graph lost the committed recursive composition assessment")
	}
}
