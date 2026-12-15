package arkea

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestPERActiveInquiryThreePerspectiveValidationIsConservativeAndRecoverable(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "three-perspective-inquiry"))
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
	question := plan.Questions[0]
	now := time.Date(2026, 12, 15, 19, 0, 0, 0, time.UTC)
	if _, err := memory.CommitPlan(ctx, plan, entity.Snapshot().Version, now); err != nil {
		t.Fatal(err)
	}

	obs := ReasoningFact{Statement: question.Target, Value: per.ZyrionIndeterminate, EvidenceCIDs: []string{"field:obs-1"}}
	if _, err := memory.ReceiveObservation(ctx, question.ID, "obs-perspective-1", "field-source", obs, entity.Snapshot().Version, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	add := func(id string, dimension InquiryValidationDimension, value per.ZyrionValue, minute int) ActiveInquiryEvent {
		event, addErr := memory.AssessObservationPerspective(ctx, question.ID, "obs-perspective-1", id, "reviewer-"+string(dimension),
			dimension, value, "Assessment under the declared "+string(dimension)+" validation perspective.",
			[]string{"assessment:" + id}, entity.Snapshot().Version, now.Add(time.Duration(minute)*time.Minute))
		if addErr != nil {
			t.Fatal(addErr)
		}
		return event
	}
	add("internal-1", InquiryValidationInternal, per.ZyrionTrue, 2)
	add("relational-1", InquiryValidationRelational, per.ZyrionTrue, 3)
	add("external-1", InquiryValidationExternal, per.ZyrionFalse, 4)

	synthesis, err := memory.SynthesizeObservationPerspectives(ctx, question.ID, "obs-perspective-1")
	if err != nil {
		t.Fatal(err)
	}
	if !synthesis.Complete || !synthesis.Disagreement || synthesis.UnifiedValue != per.ZyrionIndeterminate {
		t.Fatalf("disagreement must remain Indeterminate: %+v", synthesis)
	}
	if synthesis.InternalValue != per.ZyrionTrue || synthesis.RelationalValue != per.ZyrionTrue || synthesis.ExternalValue != per.ZyrionFalse {
		t.Fatalf("dimension values were collapsed: %+v", synthesis)
	}

	// A missing dimension is not treated as False or silently ignored.
	partial := SynthesizeActiveInquiryPerspectives([]ActiveInquiryPerspectiveEvaluation{
		{ID: "i", Dimension: InquiryValidationInternal, Value: per.ZyrionTrue},
		{ID: "r", Dimension: InquiryValidationRelational, Value: per.ZyrionTrue},
	})
	if partial.Complete || partial.UnifiedValue != per.ZyrionIndeterminate || len(partial.Missing) != 1 || partial.Missing[0] != InquiryValidationExternal {
		t.Fatalf("missing perspective must remain explicitly Indeterminate: %+v", partial)
	}

	// Conflicting assessors within one dimension also remain Indeterminate.
	conflicting := SynthesizeActiveInquiryPerspectives([]ActiveInquiryPerspectiveEvaluation{
		{ID: "i1", Dimension: InquiryValidationInternal, Value: per.ZyrionTrue},
		{ID: "i2", Dimension: InquiryValidationInternal, Value: per.ZyrionFalse},
		{ID: "r1", Dimension: InquiryValidationRelational, Value: per.ZyrionTrue},
		{ID: "e1", Dimension: InquiryValidationExternal, Value: per.ZyrionTrue},
	})
	if conflicting.UnifiedValue != per.ZyrionIndeterminate || conflicting.InternalValue != per.ZyrionIndeterminate {
		t.Fatalf("within-dimension conflict was hidden: %+v", conflicting)
	}

	// Identical delivery of a perspective evaluation is idempotent.
	version := entity.Snapshot().Version
	retry, err := memory.AssessObservationPerspective(ctx, question.ID, "obs-perspective-1", "internal-1", "reviewer-internal",
		InquiryValidationInternal, per.ZyrionTrue, "Assessment under the declared internal validation perspective.",
		[]string{"assessment:internal-1"}, version-2, now.Add(5*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	events, err := memory.Events(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range events {
		if event.EventID == retry.EventID && event.Kind == "inquiry.observation.perspective.assessed" {
			found = true
		}
	}
	if !found {
		t.Fatal("idempotent retry did not return the committed event")
	}

	restarted, err := NewPERActiveInquiryMemory(entity, store, "arkea-owner", "arkea:inquiry:append")
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := restarted.SynthesizeObservationPerspectives(ctx, question.ID, "obs-perspective-1")
	if err != nil {
		t.Fatal(err)
	}
	if recovered.UnifiedValue != per.ZyrionIndeterminate || !recovered.Disagreement || len(recovered.Assessments) != 3 {
		t.Fatalf("perspective records did not survive replay: %+v", recovered)
	}
}
