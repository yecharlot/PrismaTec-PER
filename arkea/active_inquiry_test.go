package arkea

import (
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestPlanActiveInquiriesTestsMissingPredictionAndSeeksCounterexample(t *testing.T) {
	hypothesis := compositionHypothesisForTest(t)
	facts := []ReasoningFact{
		{Statement: Statement{"u", "owns", "v"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"new:1"}},
		{Statement: Statement{"v", "located-in", "w"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"new:2"}},
		{Statement: Statement{"x", "owns", "y"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"new:3"}},
		{Statement: Statement{"y", "located-in", "z"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"new:4"}},
		{Statement: Statement{"x", "eligible-for", "z"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"new:5"}},
	}
	plan, err := PlanActiveInquiries([]CompositionHypothesis{hypothesis}, facts, 16)
	if err != nil {
		t.Fatal(err)
	}
	if plan.ID == "" || len(plan.Questions) != 2 {
		t.Fatalf("unexpected inquiry plan: %+v", plan)
	}
	modes := map[InquiryMode]Statement{}
	for _, question := range plan.Questions {
		modes[question.Mode] = question.Target
		if question.ID == "" || len(question.Paths) == 0 || len(question.EvidenceCIDs) == 0 {
			t.Fatalf("question lost identity, path, or provenance: %+v", question)
		}
	}
	if modes[InquiryTestPrediction] != (Statement{"u", "eligible-for", "w"}) {
		t.Fatalf("missing prediction was not turned into an observation request: %+v", modes)
	}
	if modes[InquirySeekCounterexample] != (Statement{"x", "eligible-for", "z"}) {
		t.Fatalf("observed prediction did not trigger a falsification search: %+v", modes)
	}
}

func TestPlanActiveInquiriesDoesNotTreatMissingOrIndeterminateAsFalse(t *testing.T) {
	hypothesis := compositionHypothesisForTest(t)
	facts := []ReasoningFact{
		{Statement: Statement{"u", "owns", "v"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
		{Statement: Statement{"v", "located-in", "w"}, Value: per.ZyrionIndeterminate, EvidenceCIDs: []string{"e2"}},
	}
	plan, err := PlanActiveInquiries([]CompositionHypothesis{hypothesis}, facts, 8)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Questions) != 1 || plan.Questions[0].Mode != InquiryTestPrediction {
		t.Fatalf("indeterminate premise was treated as a negative conclusion: %+v", plan)
	}
}

func TestPlanActiveInquiriesSkipsExplicitCounterexample(t *testing.T) {
	hypothesis := compositionHypothesisForTest(t)
	facts := []ReasoningFact{
		{Statement: Statement{"u", "owns", "v"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
		{Statement: Statement{"v", "located-in", "w"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e2"}},
		{Statement: Statement{"u", "eligible-for", "w"}, Value: per.ZyrionFalse, EvidenceCIDs: []string{"e3"}},
	}
	plan, err := PlanActiveInquiries([]CompositionHypothesis{hypothesis}, facts, 8)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Questions) != 0 {
		t.Fatalf("explicit counterexample generated another confirmation inquiry: %+v", plan)
	}
}

func TestPlanActiveInquiriesIsDeterministicAndBounded(t *testing.T) {
	hypothesis := compositionHypothesisForTest(t)
	facts := []ReasoningFact{
		{Statement: Statement{"u", "owns", "v"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
		{Statement: Statement{"v", "located-in", "w"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e2"}},
		{Statement: Statement{"x", "owns", "y"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e3"}},
		{Statement: Statement{"y", "located-in", "z"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e4"}},
	}
	first, err := PlanActiveInquiries([]CompositionHypothesis{hypothesis}, facts, 8)
	if err != nil {
		t.Fatal(err)
	}
	second, err := PlanActiveInquiries([]CompositionHypothesis{hypothesis}, facts, 8)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID || len(first.Questions) != len(second.Questions) {
		t.Fatal("equivalent inquiry inputs produced different plans")
	}
	if _, err := PlanActiveInquiries([]CompositionHypothesis{hypothesis}, facts, 0); err == nil {
		t.Fatal("unbounded or invalid question budget was accepted")
	}
}
