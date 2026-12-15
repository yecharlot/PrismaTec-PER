package arkea

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestPERIntellectualGraphImportsActiveInquiryLifecycleByReference(t *testing.T) {
	ctx := context.Background()
	storePath := filepath.Join(t.TempDir(), "active-inquiry-graph-import")
	store, err := per.OpenIPFSStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if store != nil {
			_ = store.Close()
		}
	}()
	entity, err := per.NewEntity(intellectualTestConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	memory, err := NewPERIntellectualMemory(entity, store, "arkea-owner", "arkea:intellectual:append")
	if err != nil {
		t.Fatal(err)
	}
	inquiries, err := NewPERActiveInquiryMemory(entity, store, "arkea-owner", "arkea:inquiry:append")
	if err != nil {
		t.Fatal(err)
	}
	graph, err := NewPERIntellectualGraph(entity, store, "arkea-owner", "arkea:graph:append")
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 15, 21, 0, 0, 0, time.UTC)
	hypothesis := intellectualTestHypothesis(t)
	if _, err := memory.RegisterHypothesis(ctx, hypothesis, entity.Snapshot().Version, now); err != nil {
		t.Fatal(err)
	}
	plan, err := PlanActiveInquiries([]CompositionHypothesis{hypothesis}, []ReasoningFact{
		{Statement: Statement{"u", "owns", "v"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"premise:1"}},
		{Statement: Statement{"v", "located-in", "w"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"premise:2"}},
	}, 8)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Questions) == 0 {
		t.Fatal("fixture must generate an inquiry")
	}
	question := plan.Questions[0]
	if _, err := inquiries.CommitPlan(ctx, plan, entity.Snapshot().Version, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	observation := ReasoningFact{
		Statement: question.Target, Value: per.ZyrionTrue,
		EvidenceCIDs: []string{"field-observation:1"},
	}
	if _, err := inquiries.ReceiveObservation(ctx, question.ID, "graph-observation-1", "field-source",
		observation, entity.Snapshot().Version, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	semantic, err := inquiries.AssessObservation(ctx, question.ID, "graph-observation-1", "semantic-graph-1", "semantic-reviewer",
		per.ZyrionTrue, "Semantic assessment supplied by the caller.", []string{"semantic:1"},
		entity.Snapshot().Version, now.Add(3*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	internal, err := inquiries.AssessObservationPerspective(ctx, question.ID, "graph-observation-1", "internal-graph-1", "internal-reviewer",
		InquiryValidationInternal, per.ZyrionTrue, "Internal coherence supplied by the caller.", []string{"internal:1"},
		entity.Snapshot().Version, now.Add(4*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	relational, err := inquiries.AssessObservationPerspective(ctx, question.ID, "graph-observation-1", "relational-graph-1", "relational-reviewer",
		InquiryValidationRelational, per.ZyrionTrue, "Relational coherence supplied by the caller.", []string{"relational:1"},
		entity.Snapshot().Version, now.Add(5*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	external, err := inquiries.AssessObservationPerspective(ctx, question.ID, "graph-observation-1", "external-graph-1", "external-reviewer",
		InquiryValidationExternal, per.ZyrionTrue, "External correspondence supplied by the caller.", []string{"external:1"},
		entity.Snapshot().Version, now.Add(6*time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	reassessmentFacts := append(cloneReasoningFacts(question.Paths[0].Premises), observation)
	reassessment, err := ReassessCompositionHypothesis(hypothesis, reassessmentFacts)
	if err != nil {
		t.Fatal(err)
	}
	if !reassessment.Changed {
		t.Fatal("fixture must produce a committed changed revision")
	}
	revision, err := memory.CommitReassessment(ctx, hypothesis, reassessment, entity.Snapshot().Version, now.Add(7*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	assessmentIDs := []string{semantic.EvaluationID, internal.EvaluationID, relational.EvaluationID, external.EvaluationID}
	if _, err := inquiries.ConsumeObservation(ctx, memory, question.ID, "graph-observation-1",
		revision.EventID, assessmentIDs, entity.Snapshot().Version, now.Add(8*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := inquiries.DispositionInquiry(ctx, question.ID, ActiveInquiryClosed,
		"Evidence review completed; no further observations are currently required.",
		entity.Snapshot().Version, now.Add(9*time.Minute)); err != nil {
		t.Fatal(err)
	}

	imported, err := graph.ImportActiveInquiry(ctx, inquiries, memory, entity.Snapshot().Version, now.Add(10*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	wantObjects := 17 + len(plan.Questions)
	if imported.Event == nil || imported.ImportedObjects != wantObjects {
		t.Fatalf("import result = %+v, want %d source and lifecycle objects", imported, wantObjects)
	}
	projection, err := graph.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[GraphObjectKind]int{}
	var consumption GraphObject
	for _, object := range projection.Objects {
		counts[object.Kind]++
		if object.Kind == GraphObjectInquiryConsumption {
			consumption = object
		}
	}
	if counts[GraphObjectInquiry] != len(plan.Questions)+1 || counts[GraphObjectObservation] != 1 ||
		counts[GraphObjectValidation] != 4 || counts[GraphObjectInquiryConsumption] != 1 {
		t.Fatalf("unexpected lifecycle projection counts: %+v", counts)
	}
	if consumption.ID == "" || len(consumption.Provenance) != 7 {
		t.Fatalf("consumption graph object did not retain all source links: %+v", consumption)
	}
	var payload inquiryConsumptionGraphPayload
	if err := json.Unmarshal(consumption.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.ReassessmentEventID != revision.EventID || payload.ReassessmentEventCID != revision.EventCID ||
		payload.HypothesisID != hypothesis.Candidate.ID || payload.HypothesisRevision != revision.Revision ||
		len(payload.AssessmentIDs) != 4 {
		t.Fatalf("consumption projection lost committed revision/evaluation references: %+v", payload)
	}

	repeated, err := graph.ImportActiveInquiry(ctx, inquiries, memory, entity.Snapshot().Version, now.Add(11*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if repeated.Event != nil || repeated.ImportedObjects != 0 {
		t.Fatalf("active inquiry import was not idempotent: %+v", repeated)
	}

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store = nil
	reopened, err := per.OpenIPFSStore(storePath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	recoveredEntity, err := per.RecoverEntity(ctx, intellectualTestConfig(reopened))
	if err != nil {
		t.Fatal(err)
	}
	recoveredMemory, err := NewPERIntellectualMemory(recoveredEntity, reopened, "arkea-owner", "arkea:intellectual:append")
	if err != nil {
		t.Fatal(err)
	}
	recoveredInquiries, err := NewPERActiveInquiryMemory(recoveredEntity, reopened, "arkea-owner", "arkea:inquiry:append")
	if err != nil {
		t.Fatal(err)
	}
	recoveredRecords, err := recoveredInquiries.Records(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var recoveredRecord *ActiveInquiryRecord
	for i := range recoveredRecords {
		if recoveredRecords[i].Question.ID == question.ID {
			recoveredRecord = &recoveredRecords[i]
			break
		}
	}
	if recoveredRecord == nil || recoveredRecord.Status != ActiveInquiryClosed ||
		recoveredRecord.DispositionReason != "Evidence review completed; no further observations are currently required." {
		t.Fatalf("explicit disposition did not survive PER recovery: %+v", recoveredRecord)
	}
	dispositionRetry, err := recoveredInquiries.DispositionInquiry(ctx, question.ID, ActiveInquiryClosed,
		"Evidence review completed; no further observations are currently required.",
		recoveredEntity.Snapshot().Version-1, now.Add(13*time.Minute))
	if err != nil || dispositionRetry.Kind != "inquiry.dispositioned" {
		t.Fatalf("disposition retry after recovery was not idempotent: event=%+v err=%v", dispositionRetry, err)
	}
	if _, err := recoveredInquiries.ReceiveObservation(ctx, question.ID, "late-observation", "late-source",
		observation, recoveredEntity.Snapshot().Version, now.Add(14*time.Minute)); err == nil {
		t.Fatal("closed inquiry accepted a new observation")
	}
	recoveredGraph, err := NewPERIntellectualGraph(recoveredEntity, reopened, "arkea-owner", "arkea:graph:append")
	if err != nil {
		t.Fatal(err)
	}
	recoveredProjection, err := recoveredGraph.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(recoveredProjection.Objects) != len(projection.Objects) {
		t.Fatalf("graph projection changed after PER recovery: got %d objects, want %d", len(recoveredProjection.Objects), len(projection.Objects))
	}
	recoveredImport, err := recoveredGraph.ImportActiveInquiry(ctx, recoveredInquiries, recoveredMemory,
		recoveredEntity.Snapshot().Version, now.Add(12*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if recoveredImport.Event != nil || recoveredImport.ImportedObjects != 0 {
		t.Fatalf("recovered inquiry import was not idempotent: %+v", recoveredImport)
	}
}
