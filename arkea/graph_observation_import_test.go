package arkea

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestPERIntellectualGraphImportsOnlyCommittedObservations(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "committed-observation-import"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	entity, err := per.NewEntity(intellectualTestConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	memory, err := NewPERIntellectualMemory(entity, store, "arkea-owner", "arkea:intellectual:append")
	if err != nil {
		t.Fatal(err)
	}
	graph, err := NewPERIntellectualGraph(entity, store, "arkea-owner", "arkea:graph:append")
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)
	hypothesis := intellectualTestHypothesis(t)
	created, err := memory.RegisterHypothesis(ctx, hypothesis, 0, now)
	if err != nil {
		t.Fatal(err)
	}

	// A pure active-inquiry plan is not a committed observation and must not
	// appear in the graph merely because it can be calculated.
	plan, err := PlanActiveInquiries([]CompositionHypothesis{hypothesis}, []ReasoningFact{
		{Statement: Statement{"a", "owns", "b"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
		{Statement: Statement{"b", "located-in", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e2"}},
	}, 8)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Questions) == 0 {
		t.Fatal("fixture should produce a transient inquiry plan")
	}
	empty, err := graph.ImportCommittedObservations(ctx, memory, entity.Snapshot().Version, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if empty.Event != nil || empty.ImportedObjects != 0 || entity.Snapshot().Version != 1 {
		t.Fatalf("uncommitted inquiry/facts unexpectedly changed graph state: %+v", empty)
	}

	observation := ReasoningFact{
		Statement: Statement{"a", "owns", "b"}, Value: per.ZyrionTrue,
		EvidenceCIDs: []string{"e1", "e1-independent"},
	}
	reassessment, err := ReassessCompositionHypothesis(hypothesis, []ReasoningFact{observation})
	if err != nil {
		t.Fatal(err)
	}
	revision, err := memory.CommitReassessment(ctx, hypothesis, reassessment, 1, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if revision.Reassessment == nil || len(revision.Reassessment.Observations) != 1 {
		t.Fatal("fixture did not commit observation inside reassessment event")
	}

	imported, err := graph.ImportCommittedObservations(ctx, memory, entity.Snapshot().Version, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if imported.Event == nil || imported.ImportedObjects != 2 {
		t.Fatalf("import result = %+v, want one source reference and one observation", imported)
	}
	projection, err := graph.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(projection.Objects) != 2 {
		t.Fatalf("graph objects = %d, want 2", len(projection.Objects))
	}
	var foundObservation bool
	for _, object := range projection.Objects {
		if object.Kind != GraphObjectObservation {
			continue
		}
		foundObservation = true
		if object.RootCID != entity.Identity().RootCID || len(object.Provenance) != 1 ||
			object.Provenance[0].ObjectID != "source-event:intellectual-memory:"+revision.EventID ||
			len(object.EvidenceCIDs) != 2 {
			t.Fatalf("observation lost source provenance/evidence: %+v", object)
		}
		var payload committedObservationPayload
		if err := json.Unmarshal(object.Payload, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Statement != observation.Statement || payload.Value != per.ZyrionTrue ||
			payload.HypothesisID != created.HypothesisID || payload.Revision != revision.Revision ||
			payload.SourceEventID != revision.EventID || payload.SourceEventCID != revision.EventCID ||
			payload.Observation != 0 {
			t.Fatalf("observation payload lost committed context: %+v", payload)
		}
	}
	if !foundObservation {
		t.Fatal("committed observation was not projected into the graph")
	}

	repeated, err := graph.ImportCommittedObservations(ctx, memory, entity.Snapshot().Version, now.Add(3*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if repeated.Event != nil || repeated.ImportedObjects != 0 || entity.Snapshot().Version != 3 {
		t.Fatalf("re-import was not idempotent: %+v PER version=%d", repeated, entity.Snapshot().Version)
	}
}
