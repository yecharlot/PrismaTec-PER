package arkea

import (
	"context"
	"errors"
	"testing"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

type fixedExecutor struct {
	result ExecutionResult
	err    error
}

func (e fixedExecutor) Execute(ctx context.Context, input []byte) (ExecutionResult, error) {
	if err := ctx.Err(); err != nil {
		return ExecutionResult{}, err
	}
	if e.err != nil {
		return ExecutionResult{}, e.err
	}
	return e.result, nil
}

func TestRunPairedTrialsExecutesBothOnIdenticalFrozenInputs(t *testing.T) {
	plan := ExperimentPlan{HoldoutTaskIDs: []string{"h1", "h2", "h3"}}
	tasks := []ExperimentTask{
		{ID: "h1", Input: []byte("task-one"), BudgetProfileID: "cpu-1s", Budget: time.Second},
		{ID: "h2", Input: []byte("task-two"), BudgetProfileID: "cpu-1s", Budget: time.Second},
		{ID: "h3", Input: []byte("task-three"), BudgetProfileID: "cpu-1s", Budget: time.Second},
	}
	baseline := fixedExecutor{result: ExecutionResult{
		Value: per.ZyrionFalse, Output: []byte("baseline-output"),
		UsedCapabilityIDs: []string{"source-a", "source-b"},
		EvidenceCIDs:      []string{"baseline-artifact"},
	}}
	candidate := fixedExecutor{result: ExecutionResult{
		Value: per.ZyrionTrue, Output: []byte("candidate-output"),
		UsedCapabilityIDs: []string{"new-capability", "source-a", "source-b"},
		EvidenceCIDs:      []string{"candidate-artifact"},
	}}

	trials, err := RunPairedTrials(context.Background(), plan, tasks, baseline, candidate)
	if err != nil {
		t.Fatal(err)
	}
	if len(trials) != 3 {
		t.Fatalf("trials=%d, want 3", len(trials))
	}
	for i, trial := range trials {
		if trial.Baseline.InputDigest != trial.Candidate.InputDigest {
			t.Fatalf("task %d did not use identical input digests", i)
		}
		if trial.Baseline.BudgetProfileID != trial.Candidate.BudgetProfileID {
			t.Fatalf("task %d did not use identical budget profiles", i)
		}
		if trial.Baseline.OutputDigest == trial.Candidate.OutputDigest {
			t.Fatalf("task %d unexpectedly produced identical output digests", i)
		}
	}
}

func TestRunPairedTrialsRejectsMissingOrInvalidHoldoutTasks(t *testing.T) {
	executor := fixedExecutor{result: ExecutionResult{
		Value: per.ZyrionTrue, Output: []byte("output"),
		UsedCapabilityIDs: []string{"capability"}, EvidenceCIDs: []string{"artifact"},
	}}
	plan := ExperimentPlan{HoldoutTaskIDs: []string{"h1", "h2", "h3"}}
	tasks := []ExperimentTask{{ID: "h1", Input: []byte("input"), BudgetProfileID: "budget", Budget: time.Second}}
	if _, err := RunPairedTrials(context.Background(), plan, tasks, executor, executor); err == nil {
		t.Fatal("runner accepted an incomplete holdout set")
	}
	tasks = []ExperimentTask{
		{ID: "h1", Input: []byte("input"), BudgetProfileID: "budget", Budget: time.Second},
		{ID: "h2", Input: []byte("input"), BudgetProfileID: "budget", Budget: time.Second},
		{ID: "h3", Input: nil, BudgetProfileID: "budget", Budget: time.Second},
	}
	if _, err := RunPairedTrials(context.Background(), plan, tasks, executor, executor); err == nil {
		t.Fatal("runner accepted an empty task input")
	}
}

func TestRunPairedTrialsPropagatesExecutorFailure(t *testing.T) {
	plan := ExperimentPlan{HoldoutTaskIDs: []string{"h1", "h2", "h3"}}
	tasks := []ExperimentTask{
		{ID: "h1", Input: []byte("one"), BudgetProfileID: "budget", Budget: time.Second},
		{ID: "h2", Input: []byte("two"), BudgetProfileID: "budget", Budget: time.Second},
		{ID: "h3", Input: []byte("three"), BudgetProfileID: "budget", Budget: time.Second},
	}
	good := fixedExecutor{result: ExecutionResult{
		Value: per.ZyrionTrue, Output: []byte("output"),
		UsedCapabilityIDs: []string{"capability"}, EvidenceCIDs: []string{"artifact"},
	}}
	bad := fixedExecutor{err: errors.New("execution failed")}
	if _, err := RunPairedTrials(context.Background(), plan, tasks, good, bad); err == nil {
		t.Fatal("runner suppressed candidate execution failure")
	}
}
