package arkea

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestPERActiveInquiryConsumptionRequiresAndVerifiesCommittedReassessment(t *testing.T) {
	ctx := context.Background()
	storePath := filepath.Join(t.TempDir(), "inquiry-consumption")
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
	intellectual, err := NewPERIntellectualMemory(entity, store, "arkea-owner", "arkea:intellectual:append")
	if err != nil {
		t.Fatal(err)
	}
	inquiries, err := NewPERActiveInquiryMemory(entity, store, "arkea-owner", "arkea:inquiry:append")
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	hypothesis := intellectualTestHypothesis(t)
	if _, err := intellectual.RegisterHypothesis(ctx, hypothesis, entity.Snapshot().Version, now); err != nil {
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
		EvidenceCIDs: []string{"external-observation:1"},
	}
	if _, err := inquiries.ReceiveObservation(ctx, question.ID, "consumable-observation-1", "observer-field",
		observation, entity.Snapshot().Version, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	semantic, err := inquiries.AssessObservation(ctx, question.ID, "consumable-observation-1", "semantic-1", "semantic-reviewer",
		per.ZyrionTrue, "The observed proposition is consistent with the evaluated context.",
		[]string{"semantic-evidence:1"}, entity.Snapshot().Version, now.Add(3*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	internal, err := inquiries.AssessObservationPerspective(ctx, question.ID, "consumable-observation-1", "internal-1", "internal-reviewer",
		InquiryValidationInternal, per.ZyrionTrue, "The observation is internally coherent.",
		[]string{"internal-evidence:1"}, entity.Snapshot().Version, now.Add(4*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	relational, err := inquiries.AssessObservationPerspective(ctx, question.ID, "consumable-observation-1", "relational-1", "relational-reviewer",
		InquiryValidationRelational, per.ZyrionTrue, "The observation is consistent with the linked abstractions.",
		[]string{"relational-evidence:1"}, entity.Snapshot().Version, now.Add(5*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	external, err := inquiries.AssessObservationPerspective(ctx, question.ID, "consumable-observation-1", "external-1", "external-reviewer",
		InquiryValidationExternal, per.ZyrionTrue, "The observation corresponds to the supplied environmental evidence.",
		[]string{"external-evidence:1"}, entity.Snapshot().Version, now.Add(6*time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	reassessmentObservations := append(cloneReasoningFacts(question.Paths[0].Premises), observation)
	reassessment, err := ReassessCompositionHypothesis(hypothesis, reassessmentObservations)
	if err != nil {
		t.Fatal(err)
	}
	if !reassessment.Changed {
		t.Fatal("fixture must produce a changed reassessment")
	}
	committed, err := intellectual.CommitReassessment(ctx, hypothesis, reassessment, entity.Snapshot().Version, now.Add(7*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	assessmentIDs := []string{semantic.EvaluationID, internal.EvaluationID, relational.EvaluationID, external.EvaluationID}
	consumed, err := inquiries.ConsumeObservation(ctx, intellectual, question.ID, "consumable-observation-1",
		committed.EventID, assessmentIDs, entity.Snapshot().Version, now.Add(8*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if consumed.Kind != "inquiry.observation.consumed" || consumed.SchemaVersion != activeInquirySchema ||
		consumed.ReassessmentEventCID != committed.EventCID ||
		consumed.HypothesisID != hypothesis.Candidate.ID || consumed.HypothesisRevision != committed.Revision {
		t.Fatalf("consumption did not retain exact reassessment provenance: %+v", consumed)
	}
	if err := inquiries.VerifyConsumptionLinks(ctx, intellectual); err != nil {
		t.Fatalf("consumption cross-stream verification failed: %v", err)
	}

	version := entity.Snapshot().Version
	retry, err := inquiries.ConsumeObservation(ctx, intellectual, question.ID, "consumable-observation-1",
		committed.EventID, assessmentIDs, version-1, now.Add(9*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if retry.EventID != consumed.EventID || entity.Snapshot().Version != version {
		t.Fatal("consumption retry duplicated a committed usage event")
	}

	restarted, err := NewPERActiveInquiryMemory(entity, store, "arkea-owner", "arkea:inquiry:append")
	if err != nil {
		t.Fatal(err)
	}
	if err := restarted.VerifyConsumptionLinks(ctx, intellectual); err != nil {
		t.Fatalf("recovered consumption link failed validation: %v", err)
	}
	records, err := restarted.Records(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records {
		if record.Question.ID == question.ID {
			if len(record.Observations) != 1 || len(record.Observations[0].Consumptions) != 1 {
				t.Fatalf("consumption lifecycle did not recover: %+v", record.Observations)
			}
			return
		}
	}
	t.Fatal("inquiry record disappeared after consumption")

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
	recoveredIntellectual, err := NewPERIntellectualMemory(recoveredEntity, reopened, "arkea-owner", "arkea:intellectual:append")
	if err != nil {
		t.Fatal(err)
	}
	recoveredInquiries, err := NewPERActiveInquiryMemory(recoveredEntity, reopened, "arkea-owner", "arkea:inquiry:append")
	if err != nil {
		t.Fatal(err)
	}
	if err := recoveredInquiries.VerifyConsumptionLinks(ctx, recoveredIntellectual); err != nil {
		t.Fatalf("cross-stream consumption did not survive PER entity recovery: %v", err)
	}
}
