package arkea

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestPERIntellectualGraphImportsIntellectualMemoryByReference(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "memory-graph-import"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	config := intellectualTestConfig(store)
	config.Identity.RootCID = graphPersistenceRoot
	config.Authority = per.NewAuthority("graph-owner", nil)
	entity, err := per.NewEntity(config)
	if err != nil {
		t.Fatal(err)
	}
	memory, err := NewPERIntellectualMemory(entity, store, "graph-owner", "arkea:intellectual:append")
	if err != nil {
		t.Fatal(err)
	}
	graph, err := NewPERIntellectualGraph(entity, store, "graph-owner", "arkea:graph:append")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC)
	hypothesis := intellectualTestHypothesis(t)
	created, err := memory.RegisterHypothesis(ctx, hypothesis, 0, now)
	if err != nil {
		t.Fatal(err)
	}

	imported, err := graph.ImportIntellectualMemory(ctx, memory, entity.Snapshot().Version, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if imported.Event == nil || imported.ImportedObjects != 2 {
		t.Fatalf("import result = %+v, want event and two linked objects", imported)
	}
	projection, err := graph.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(projection.Objects) != 2 {
		t.Fatalf("graph objects = %d, want source event and hypothesis", len(projection.Objects))
	}
	var foundHypothesis bool
	for _, object := range projection.Objects {
		if object.Kind == GraphObjectHypothesis {
			foundHypothesis = true
			if object.Version != created.Revision || len(object.Provenance) != 1 ||
				object.Provenance[0].ObjectID != "source-event:intellectual-memory:"+created.EventID {
				t.Fatalf("hypothesis graph reference lost source provenance: %+v", object)
			}
		}
	}
	if !foundHypothesis {
		t.Fatal("imported hypothesis object is missing")
	}

	repeated, err := graph.ImportIntellectualMemory(ctx, memory, entity.Snapshot().Version, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if repeated.Event != nil || repeated.ImportedObjects != 0 || entity.Snapshot().Version != 2 {
		t.Fatalf("idempotent import appended graph state: %+v version=%d", repeated, entity.Snapshot().Version)
	}
}

func TestPERIntellectualGraphImportsACIPWithoutTakingSourceAuthority(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "acip-graph-import"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	graphEntity, err := per.NewEntity(graphPersistenceConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	graph, err := NewPERIntellectualGraph(graphEntity, store, "graph-owner", "arkea:graph:append")
	if err != nil {
		t.Fatal(err)
	}
	acipEntity, err := per.NewEntity(acipPERConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	protocol, err := NewPERCooperativeProtocol(acipEntity, store, "arkea-owner", "acip:append")
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	input := ContributionInput{
		Origin:        ExternalOrigin{Provider: "declared-provider", Model: "external-model"},
		ParentRootCID: graphPersistenceRoot, ParentVersion: 4,
		Claims: []ReasoningFact{{Statement: Statement{"entity", "has-property", "value"}, Value: per.ZyrionTrue}},
	}
	received, err := protocol.SubmitContributionContext(ctx, input, now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = protocol.EvaluateContributionContext(ctx, received.ID, 4, contributionAssessments(), now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	imported, err := graph.ImportACIP(ctx, protocol, graphEntity.Snapshot().Version, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if imported.Event == nil || imported.ImportedObjects != 4 {
		t.Fatalf("ACIP import result = %+v, want two source events and two contribution versions", imported)
	}
	projection, err := graph.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var contributionVersions int
	for _, object := range projection.Objects {
		if object.Kind == GraphObjectContribution {
			contributionVersions++
			if object.RootCID != graphPersistenceRoot || len(object.Provenance) != 1 {
				t.Fatalf("ACIP contribution lost graph ownership or source provenance: %+v", object)
			}
		}
	}
	if contributionVersions != 2 {
		t.Fatalf("contribution versions = %d, want 2", contributionVersions)
	}

	repeated, err := graph.ImportACIP(ctx, protocol, graphEntity.Snapshot().Version, now.Add(3*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if repeated.Event != nil || repeated.ImportedObjects != 0 || graphEntity.Snapshot().Version != 1 {
		t.Fatalf("idempotent ACIP import appended graph state: %+v version=%d", repeated, graphEntity.Snapshot().Version)
	}
}
