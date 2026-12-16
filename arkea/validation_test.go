package arkea

import (
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func assessments(internal, relational, external per.ZyrionValue) []DimensionAssessment {
	return []DimensionAssessment{
		{Dimension: DimensionInternal, Value: internal, Context: "declared structure", Rationale: "internal assessment"},
		{Dimension: DimensionRelational, Value: relational, Context: "related abstractions", Rationale: "relational assessment"},
		{Dimension: DimensionExternal, Value: external, Context: "observed environment", Rationale: "external assessment"},
	}
}

func TestUnifyValidationAcceptsOnlyThreeSupportedDimensions(t *testing.T) {
	report, err := UnifyValidation(assessments(per.ZyrionTrue, per.ZyrionTrue, per.ZyrionTrue))
	if err != nil {
		t.Fatal(err)
	}
	if report.Value != per.ZyrionTrue || report.Decision != DecisionAccept {
		t.Fatalf("unexpected report: %+v", report)
	}
	if len(report.Assessments) != 3 {
		t.Fatalf("dimensions=%d, want 3", len(report.Assessments))
	}
}

func TestUnifyValidationDoesNotMajorityVoteAwayContradiction(t *testing.T) {
	items := assessments(per.ZyrionTrue, per.ZyrionTrue, per.ZyrionFalse)
	items[2].Failure = FailureCorrectable
	report, err := UnifyValidation(items)
	if err != nil {
		t.Fatal(err)
	}
	if report.Value != per.ZyrionFalse || report.Decision != DecisionCorrect {
		t.Fatalf("external contradiction was outvoted: %+v", report)
	}
}

func TestUnifyValidationPreservesIndeterminate(t *testing.T) {
	report, err := UnifyValidation(assessments(per.ZyrionTrue, per.ZyrionIndeterminate, per.ZyrionTrue))
	if err != nil {
		t.Fatal(err)
	}
	if report.Value != per.ZyrionIndeterminate || report.Decision != DecisionGatherEvidence {
		t.Fatalf("indeterminate was not preserved: %+v", report)
	}
}

func TestUnifyValidationRequestsNewAbstractionForStructuralInsufficiency(t *testing.T) {
	items := assessments(per.ZyrionTrue, per.ZyrionFalse, per.ZyrionTrue)
	items[1].Failure = FailureStructuralInsufficiency
	report, err := UnifyValidation(items)
	if err != nil {
		t.Fatal(err)
	}
	if report.Decision != DecisionGenerateAbstraction {
		t.Fatalf("decision=%v, want generate abstraction", report.Decision)
	}
}

func TestUnifyValidationRequiresEveryPermanentDimension(t *testing.T) {
	items := assessments(per.ZyrionTrue, per.ZyrionTrue, per.ZyrionTrue)
	if _, err := UnifyValidation(items[:2]); err == nil {
		t.Fatal("validation accepted without the external dimension")
	}
	items[2].Dimension = DimensionInternal
	if _, err := UnifyValidation(items); err == nil {
		t.Fatal("validation accepted duplicate dimensions")
	}
}

func TestUnifyValidationRejectsInvalidZyrionAndContext(t *testing.T) {
	items := assessments(per.ZyrionTrue, per.ZyrionTrue, per.ZyrionTrue)
	items[0].Value = per.ZyrionValue(7)
	if _, err := UnifyValidation(items); err == nil {
		t.Fatal("invalid Zyrion value was accepted")
	}
	items = assessments(per.ZyrionTrue, per.ZyrionTrue, per.ZyrionTrue)
	items[0].Context = ""
	if _, err := UnifyValidation(items); err == nil {
		t.Fatal("missing validation context was accepted")
	}
}
