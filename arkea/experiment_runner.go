package arkea

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// ExperimentTask is a frozen holdout input and its declared resource budget.
// The input bytes must be immutable for the duration of a paired run.
type ExperimentTask struct {
	ID              string
	Input           []byte
	BudgetProfileID string
	Budget          time.Duration
}

// ExecutionResult is produced by executing a real baseline or candidate
// implementation. Evidence references must point to externally retained
// execution artifacts; the runner does not authenticate those artifacts.
type ExecutionResult struct {
	Value             per.ZyrionValue
	Output            []byte
	UsedCapabilityIDs []string
	EvidenceCIDs      []string
}

// CapabilityExecutor executes one concrete implementation against task input.
// Implementations must honor context cancellation and must not mutate Input.
type CapabilityExecutor interface {
	Execute(context.Context, []byte) (ExecutionResult, error)
}

// RunPairedTrials executes the baseline and candidate on identical frozen
// inputs with the same per-run timeout. It records output digests and declared
// capability use, but does not claim that evidence or reviewer identities are
// independently authenticated.
func RunPairedTrials(
	ctx context.Context,
	plan ExperimentPlan,
	tasks []ExperimentTask,
	baseline CapabilityExecutor,
	candidate CapabilityExecutor,
) ([]PairedTrial, error) {
	if ctx == nil || baseline == nil || candidate == nil {
		return nil, fmt.Errorf("arkea: context, baseline, and candidate executors are required")
	}
	if len(tasks) != len(plan.HoldoutTaskIDs) || len(tasks) < 3 {
		return nil, fmt.Errorf("arkea: one frozen task is required for every holdout ID")
	}

	taskByID := make(map[string]ExperimentTask, len(tasks))
	for _, task := range tasks {
		if strings.TrimSpace(task.ID) == "" || len(task.Input) == 0 ||
			strings.TrimSpace(task.BudgetProfileID) == "" || task.Budget <= 0 {
			return nil, fmt.Errorf("arkea: task requires ID, input, budget profile, and positive budget")
		}
		if _, exists := taskByID[task.ID]; exists {
			return nil, fmt.Errorf("arkea: duplicate task %q", task.ID)
		}
		taskByID[task.ID] = task
	}

	trials := make([]PairedTrial, 0, len(plan.HoldoutTaskIDs))
	for _, taskID := range plan.HoldoutTaskIDs {
		task, exists := taskByID[taskID]
		if !exists {
			return nil, fmt.Errorf("arkea: missing frozen holdout task %q", taskID)
		}
		inputDigest := digest(task.Input)
		baselineObservation, err := executeObservation(ctx, baseline, task, inputDigest)
		if err != nil {
			return nil, fmt.Errorf("arkea: baseline task %q: %w", taskID, err)
		}
		candidateObservation, err := executeObservation(ctx, candidate, task, inputDigest)
		if err != nil {
			return nil, fmt.Errorf("arkea: candidate task %q: %w", taskID, err)
		}
		trials = append(trials, PairedTrial{
			Baseline:  baselineObservation,
			Candidate: candidateObservation,
		})
	}
	return trials, nil
}

func executeObservation(
	parent context.Context,
	executor CapabilityExecutor,
	task ExperimentTask,
	inputDigest string,
) (TrialObservation, error) {
	ctx, cancel := context.WithTimeout(parent, task.Budget)
	defer cancel()

	result, err := executor.Execute(ctx, append([]byte(nil), task.Input...))
	if err != nil {
		return TrialObservation{}, err
	}
	if !result.Value.Valid() || len(result.Output) == 0 {
		return TrialObservation{}, fmt.Errorf("executor returned invalid outcome or empty output")
	}
	observation := TrialObservation{
		TaskID:            task.ID,
		InputDigest:       inputDigest,
		BudgetProfileID:   task.BudgetProfileID,
		Value:             result.Value,
		OutputDigest:      digest(result.Output),
		UsedCapabilityIDs: append([]string(nil), result.UsedCapabilityIDs...),
		EvidenceCIDs:      append([]string(nil), result.EvidenceCIDs...),
	}
	if err := validateObservation(observation); err != nil {
		return TrialObservation{}, err
	}
	return observation, nil
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}
