package arkea

import (
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func supportedExperimentFixture(t *testing.T) (AbstractionCandidate, ExperimentPlan, []PairedTrial, []NoveltyReview) {
	t.Helper()
	request, _ := generatorRequest(t)
	request.NeedAssessments[1].Failure = FailureStructuralInsufficiency
	candidate, err := GenerateCandidate(request)
	if err != nil {
		t.Fatal(err)
	}
	plan := ExperimentPlan{
		ID:                    "experiment-conditional-relations-v1",
		CandidateID:           candidate.CandidateID,
		CandidateCapabilityID: "conditional-relation-assessment",
		BaselineCapabilityIDs: []string{"recognize-relations", "evaluate-conditions"},
		DevelopmentTaskIDs:    []string{"dev-1", "dev-2"},
		HoldoutTaskIDs:        []string{"holdout-1", "holdout-2", "holdout-3"},
	}
	trials := make([]PairedTrial, 0, len(plan.HoldoutTaskIDs))
	for _, taskID := range plan.HoldoutTaskIDs {
		trials = append(trials, PairedTrial{
			Baseline: TrialObservation{
				TaskID: taskID, InputDigest: "input-" + taskID, BudgetProfileID: "budget-v1",
				Value: per.ZyrionFalse, OutputDigest: "baseline-output-" + taskID,
				UsedCapabilityIDs: []string{"recognize-relations", "evaluate-conditions"},
				EvidenceCIDs:      []string{"baseline-evidence-" + taskID},
			},
			Candidate: TrialObservation{
				TaskID: taskID, InputDigest: "input-" + taskID, BudgetProfileID: "budget-v1",
				Value: per.ZyrionTrue, OutputDigest: "candidate-output-" + taskID,
				UsedCapabilityIDs: []string{"conditional-relation-assessment", "recognize-relations", "evaluate-conditions"},
				EvidenceCIDs:      []string{"candidate-evidence-" + taskID},
			},
		})
	}
	reviews := []NoveltyReview{
		{ReviewerID: "reviewer-a", Independent: true, Value: per.ZyrionTrue, Rationale: "candidate demonstrates a distinct conditional assessment operation", EvidenceCIDs: []string{"review-a-evidence"}},
		{ReviewerID: "reviewer-b", Independent: true, Value: per.ZyrionTrue, Rationale: "held-out results are not explained by baseline behavior", EvidenceCIDs: []string{"review-b-evidence"}},
	}
	return candidate, plan, trials, reviews
}

func TestEvaluateExperimentSupportsOnlyBoundedHoldoutAdvantage(t *testing.T) {
	candidate, plan, trials, reviews := supportedExperimentFixture(t)
	report, err := EvaluateExperiment(candidate, plan, trials, reviews)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != ExperimentSupported || len(report.PassedTasks) != 3 {
		t.Fatalf("expected bounded support on every holdout task, got %+v", report)
	}
}

func TestEvaluateExperimentRejectsWhenBaselineAlreadySolvesTask(t *testing.T) {
	candidate, plan, trials, reviews := supportedExperimentFixture(t)
	trials[0].Baseline.Value = per.ZyrionTrue
	report, err := EvaluateExperiment(candidate, plan, trials, reviews)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != ExperimentRejected {
		t.Fatalf("baseline success must reject claimed capability gap: %+v", report)
	}
}

func TestEvaluateExperimentDoesNotPromoteIndeterminateResults(t *testing.T) {
	candidate, plan, trials, reviews := supportedExperimentFixture(t)
	trials[1].Candidate.Value = per.ZyrionIndeterminate
	report, err := EvaluateExperiment(candidate, plan, trials, reviews)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != ExperimentInconclusive || len(report.UnclearTasks) != 1 {
		t.Fatalf("indeterminate candidate result was not preserved: %+v", report)
	}
}

func TestEvaluateExperimentRequiresIndependentNoveltyReviews(t *testing.T) {
	candidate, plan, trials, reviews := supportedExperimentFixture(t)
	reviews = reviews[:1]
	report, err := EvaluateExperiment(candidate, plan, trials, reviews)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != ExperimentInconclusive {
		t.Fatalf("one reviewer cannot support novelty: %+v", report)
	}
}

func TestEvaluateExperimentRejectsDevelopmentHoldoutOverlap(t *testing.T) {
	candidate, plan, trials, reviews := supportedExperimentFixture(t)
	plan.DevelopmentTaskIDs = append(plan.DevelopmentTaskIDs, plan.HoldoutTaskIDs[0])
	if _, err := EvaluateExperiment(candidate, plan, trials, reviews); err == nil {
		t.Fatal("experiment accepted a task used for both development and holdout")
	}
}

func TestEvaluateExperimentRequiresCandidateAndSourceCapabilities(t *testing.T) {
	candidate, plan, trials, reviews := supportedExperimentFixture(t)
	trials[0].Candidate.UsedCapabilityIDs = []string{"conditional-relation-assessment"}
	if _, err := EvaluateExperiment(candidate, plan, trials, reviews); err == nil {
		t.Fatal("candidate trial omitted declared source capabilities")
	}
}

func TestEvaluateExperimentRequiresEvidenceAndPairedTasks(t *testing.T) {
	candidate, plan, trials, reviews := supportedExperimentFixture(t)
	trials[0].Candidate.EvidenceCIDs = nil
	if _, err := EvaluateExperiment(candidate, plan, trials, reviews); err == nil {
		t.Fatal("candidate result without evidence was accepted")
	}

	candidate, plan, trials, reviews = supportedExperimentFixture(t)
	trials[0].Candidate.TaskID = "different-task"
	if _, err := EvaluateExperiment(candidate, plan, trials, reviews); err == nil {
		t.Fatal("mismatched paired task IDs were accepted")
	}
}

func TestEvaluateExperimentRequiresMatchedBaselineAndCandidateCapabilities(t *testing.T) {
	candidate, plan, trials, reviews := supportedExperimentFixture(t)
	trials[0].Baseline.UsedCapabilityIDs = []string{"recognize-relations"}
	if _, err := EvaluateExperiment(candidate, plan, trials, reviews); err == nil {
		t.Fatal("baseline did not exercise every declared source capability")
	}

	candidate, plan, trials, reviews = supportedExperimentFixture(t)
	trials[0].Candidate.UsedCapabilityIDs = append(trials[0].Candidate.UsedCapabilityIDs, "undeclared-capability")
	if _, err := EvaluateExperiment(candidate, plan, trials, reviews); err == nil {
		t.Fatal("candidate used an undeclared capability")
	}
}

func TestEvaluateExperimentRequiresDistinctCandidateCapability(t *testing.T) {
	candidate, plan, trials, reviews := supportedExperimentFixture(t)
	plan.CandidateCapabilityID = "recognize-relations"
	if _, err := EvaluateExperiment(candidate, plan, trials, reviews); err == nil {
		t.Fatal("experiment treated a source capability as a new candidate capability")
	}
}

func TestEvaluateExperimentRequiresIdenticalInputsAndBudgets(t *testing.T) {
	candidate, plan, trials, reviews := supportedExperimentFixture(t)
	trials[0].Candidate.InputDigest = "different-input"
	if _, err := EvaluateExperiment(candidate, plan, trials, reviews); err == nil {
		t.Fatal("paired trial accepted different task inputs")
	}

	candidate, plan, trials, reviews = supportedExperimentFixture(t)
	trials[0].Candidate.BudgetProfileID = "larger-budget"
	if _, err := EvaluateExperiment(candidate, plan, trials, reviews); err == nil {
		t.Fatal("paired trial accepted different resource budgets")
	}
}
