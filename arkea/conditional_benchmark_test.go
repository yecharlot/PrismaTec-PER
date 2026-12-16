package arkea

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestConditionalPathBenchmarkExecutesCompositionButDoesNotOverclaimNovelty(t *testing.T) {
	request, _ := generatorRequest(t)
	request.NeedAssessments[1].Failure = FailureStructuralInsufficiency
	candidate, err := GenerateCandidate(request)
	if err != nil {
		t.Fatal(err)
	}
	plan := ExperimentPlan{
		ID:                    "conditional-path-composition-v1",
		CandidateID:           candidate.CandidateID,
		CandidateCapabilityID: candidate.Descriptor.Capabilities[0].ID,
		BaselineCapabilityIDs: []string{"recognize-relations", "evaluate-conditions"},
		DevelopmentTaskIDs:    []string{"development-a", "development-b"},
		HoldoutTaskIDs:        []string{"holdout-short", "holdout-medium", "holdout-long"},
	}
	makeTask := func(id string, nodes []string) ExperimentTask {
		facts := make([]ReasoningFact, 0, len(nodes)-1)
		for i := 0; i < len(nodes)-1; i++ {
			facts = append(facts, ReasoningFact{
				Statement:    Statement{Subject: nodes[i], Predicate: "connected-to", Object: nodes[i+1]},
				Value:        per.ZyrionTrue,
				EvidenceCIDs: []string{"evidence:" + id + ":" + nodes[i]},
			})
		}
		input, err := json.Marshal(ConditionalPathTask{From: nodes[0], To: nodes[len(nodes)-1], Facts: facts})
		if err != nil {
			t.Fatal(err)
		}
		return ExperimentTask{ID: id, Input: input, BudgetProfileID: "cpu-1s-v1", Budget: time.Second}
	}
	tasks := []ExperimentTask{
		makeTask("holdout-short", []string{"a", "b", "c"}),
		makeTask("holdout-medium", []string{"d", "e", "f", "g"}),
		makeTask("holdout-long", []string{"h", "i", "j", "k", "l"}),
	}
	result, err := RunConditionalPathBenchmark(context.Background(), candidate, plan, tasks)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Trials) != 3 {
		t.Fatalf("trials=%d, want 3", len(result.Trials))
	}
	for i, trial := range result.Trials {
		if trial.Baseline.Value != per.ZyrionIndeterminate {
			t.Fatalf("baseline task %d converted missing direct edge into a definite false: %+v", i, trial.Baseline)
		}
		if trial.Candidate.Value != per.ZyrionTrue {
			t.Fatalf("recursive candidate failed to establish the path on task %d: %+v", i, trial.Candidate)
		}
		if trial.Baseline.InputDigest != trial.Candidate.InputDigest ||
			trial.Baseline.BudgetProfileID != trial.Candidate.BudgetProfileID {
			t.Fatalf("task %d did not preserve paired conditions", i)
		}
	}
	if result.Report.Status != ExperimentInconclusive {
		t.Fatalf("without independent novelty review, benchmark must remain inconclusive: %+v", result.Report)
	}
	if len(result.Report.UnclearTasks) != 3 {
		t.Fatalf("baseline uncertainty was not preserved: %+v", result.Report)
	}
}
