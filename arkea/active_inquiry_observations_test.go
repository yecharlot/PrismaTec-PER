package arkea

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestPERActiveInquiryMemoryReceivesMultipleIndependentObservations(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "multi-observation-inquiry"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	entity, err := per.NewEntity(intellectualTestConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	memory, err := NewPERActiveInquiryMemory(entity, store, "arkea-owner", "arkea:inquiry:append")
	if err != nil {
		t.Fatal(err)
	}

	hypothesis := intellectualTestHypothesis(t)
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
	now := time.Date(2026, 12, 15, 18, 0, 0, 0, time.UTC)
	opened, err := memory.CommitPlan(ctx, plan, entity.Snapshot().Version, now)
	if err != nil {
		t.Fatal(err)
	}
	question := plan.Questions[0]
	first := ReasoningFact{
		Statement: question.Target, Value: per.ZyrionTrue,
		EvidenceCIDs: []string{"source-a:evidence-1"},
	}
	firstEvent, err := memory.ReceiveObservation(ctx, question.ID, "observation-a-001", "observer-a", first, entity.Snapshot().Version, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if firstEvent.Kind != "inquiry.observation.received" || firstEvent.ObservationID != "observation-a-001" {
		t.Fatalf("unexpected receipt event: %+v", firstEvent)
	}

	// Same proposition, independent source and evidence: this is not a duplicate.
	second := ReasoningFact{
		Statement: question.Target, Value: per.ZyrionTrue,
		EvidenceCIDs: []string{"source-b:evidence-9"},
	}
	secondEvent, err := memory.ReceiveObservation(ctx, question.ID, "observation-b-009", "observer-b", second, entity.Snapshot().Version, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if secondEvent.EventID == firstEvent.EventID {
		t.Fatal("independent observation identities collapsed into one event")
	}

	semanticEvent, err := memory.AssessObservation(
		ctx, question.ID, "observation-a-001", "semantic-review-001", "arkea-semantic-reviewer",
		per.ZyrionTrue, "The proposition is supported by the assessed semantic context.",
		[]string{"semantic:evidence-1"}, entity.Snapshot().Version, now.Add(3*time.Minute),
	)
	if err != nil {
		t.Fatal(err)
	}
	provenanceEvent, err := memory.AssessObservationProvenance(
		ctx, question.ID, "observation-a-001", "provenance-review-001", "arkea-provenance-reviewer",
		per.ZyrionIndeterminate, "The supplied reference does not establish the origin or custody.",
		[]string{"provenance:check-1"}, entity.Snapshot().Version, now.Add(4*time.Minute),
	)
	if err != nil {
		t.Fatal(err)
	}
	if semanticEvent.Kind != "inquiry.observation.assessed" || provenanceEvent.Kind != "inquiry.provenance.assessed" {
		t.Fatalf("semantic and provenance assessments were not separated: %s / %s", semanticEvent.Kind, provenanceEvent.Kind)
	}

	versionAfterTwo := entity.Snapshot().Version
	assessmentRetry, err := memory.AssessObservation(
		ctx, question.ID, "observation-a-001", "semantic-review-001", "arkea-semantic-reviewer",
		per.ZyrionTrue, "The proposition is supported by the assessed semantic context.",
		[]string{"semantic:evidence-1"}, versionAfterTwo-1, now.Add(5*time.Minute),
	)
	if err != nil {
		t.Fatal(err)
	}
	if assessmentRetry.EventID != semanticEvent.EventID || entity.Snapshot().Version != versionAfterTwo {
		t.Fatal("assessment redelivery was not idempotent")
	}
	if _, err := memory.AssessObservation(
		ctx, question.ID, "observation-a-001", "semantic-review-001", "arkea-semantic-reviewer",
		per.ZyrionFalse, "Conflicting evaluation content.", nil, versionAfterTwo, now.Add(6*time.Minute),
	); err == nil {
		t.Fatal("evaluation identity reused with different content was accepted")
	}
	retry, err := memory.ReceiveObservation(ctx, question.ID, "observation-a-001", "observer-a", first, versionAfterTwo-1, now.Add(3*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if retry.EventID != firstEvent.EventID || entity.Snapshot().Version != versionAfterTwo {
		t.Fatal("identical redelivery was not idempotent")
	}

	conflict := cloneFact(first)
	conflict.Value = per.ZyrionFalse
	if _, err := memory.ReceiveObservation(ctx, question.ID, "observation-a-001", "observer-a", conflict, versionAfterTwo, now.Add(4*time.Minute)); err == nil {
		t.Fatal("same observation identity with changed content was accepted")
	}
	if _, err := memory.ReceiveObservation(ctx, question.ID, "observation-a-001", "observer-c", first, versionAfterTwo, now.Add(5*time.Minute)); err == nil {
		t.Fatal("same observation identity from a different declared source was accepted")
	}

	records, err := memory.Records(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, record := range records {
		if record.Question.ID != question.ID {
			continue
		}
		found = true
		if record.Status != ActiveInquiryPending {
			t.Fatalf("receiving observations closed the inquiry: %s", record.Status)
		}
		if len(record.Observations) != 2 {
			t.Fatalf("stored observations=%d want=2", len(record.Observations))
		}
		if len(record.Observations[0].Assessments) != 1 || len(record.Observations[0].ProvenanceAssessments) != 1 {
			t.Fatalf("semantic/provenance assessments were not retained separately: %+v", record.Observations[0])
		}
		if record.Observations[0].Assessments[0].Value != per.ZyrionTrue ||
			record.Observations[0].ProvenanceAssessments[0].Value != per.ZyrionIndeterminate ||
			record.Observations[0].Fact.Value != per.ZyrionTrue {
			t.Fatal("assessment overwrote the received fact or collapsed provenance into semantic truth")
		}
		if record.Observations[0].SourceID == record.Observations[1].SourceID {
			t.Fatal("independent declared sources were not preserved")
		}
	}
	if !found {
		t.Fatal("inquiry record disappeared")
	}

	events, err := memory.Events(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 5 || events[0].EventCID != opened.EventCID {
		t.Fatalf("event history length/order invalid: %d", len(events))
	}

	restarted, err := NewPERActiveInquiryMemory(entity, store, "arkea-owner", "arkea:inquiry:append")
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := restarted.Records(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range recovered {
		if record.Question.ID != question.ID {
			continue
		}
		if record.Status != ActiveInquiryPending || len(record.Observations) != 2 {
			t.Fatalf("multi-observation lifecycle did not recover: %+v", record)
		}
		if len(record.Observations[0].Assessments) != 1 || len(record.Observations[0].ProvenanceAssessments) != 1 {
			t.Fatal("semantic and provenance assessments did not survive recovery")
		}
	}
}
