package arkea

import (
	"fmt"
	"sort"
	"strings"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// ExperimentStatus is deliberately narrower than an intelligence claim.
type ExperimentStatus uint8

const (
	ExperimentInconclusive ExperimentStatus = iota + 1
	ExperimentRejected
	ExperimentSupported
)

// TrialObservation is a recorded execution outcome. ARKEA does not execute
// capabilities or verify external evidence; it checks the submitted record.
type TrialObservation struct {
	TaskID            string          `json:"task_id"`
	InputDigest       string          `json:"input_digest"`
	BudgetProfileID   string          `json:"budget_profile_id"`
	Value             per.ZyrionValue `json:"value"`
	OutputDigest      string          `json:"output_digest"`
	UsedCapabilityIDs []string        `json:"used_capability_ids"`
	EvidenceCIDs      []string        `json:"evidence_cids"`
}

// PairedTrial compares the original structure and the candidate on the same
// holdout task under the same declared task specification.
type PairedTrial struct {
	Baseline  TrialObservation `json:"baseline"`
	Candidate TrialObservation `json:"candidate"`
}

// NoveltyReview records an independent review of whether the result is more
// than replay of a pre-existing rule. Reviewer identity is a declared reference,
// not a cryptographically authenticated identity in this first protocol.
type NoveltyReview struct {
	ReviewerID   string          `json:"reviewer_id"`
	Independent  bool            `json:"independent"`
	Value        per.ZyrionValue `json:"value"`
	Rationale    string          `json:"rationale"`
	EvidenceCIDs []string        `json:"evidence_cids"`
}

// ExperimentPlan fixes the held-out tasks and baseline before evaluation.
// Development tasks must never appear in HoldoutTaskIDs.
type ExperimentPlan struct {
	ID                    string   `json:"id"`
	CandidateID           string   `json:"candidate_id"`
	CandidateCapabilityID string   `json:"candidate_capability_id"`
	BaselineCapabilityIDs []string `json:"baseline_capability_ids"`
	DevelopmentTaskIDs    []string `json:"development_task_ids"`
	HoldoutTaskIDs        []string `json:"holdout_task_ids"`
}

// ExperimentReport states what the paired observations support. It does not
// prove emergence, general intelligence, or autonomous discovery.
type ExperimentReport struct {
	PlanID       string           `json:"plan_id"`
	CandidateID  string           `json:"candidate_id"`
	Status       ExperimentStatus `json:"status"`
	PassedTasks  []string         `json:"passed_tasks,omitempty"`
	FailedTasks  []string         `json:"failed_tasks,omitempty"`
	UnclearTasks []string         `json:"unclear_tasks,omitempty"`
	Explanation  string           `json:"explanation"`
}

// EvaluateExperiment evaluates a predeclared, paired holdout experiment.
// Support requires every holdout baseline to fail, every candidate to succeed,
// all declared source capabilities to be used, and two independent positive
// novelty reviews. Missing/indeterminate evidence never becomes a pass.
func EvaluateExperiment(
	candidate AbstractionCandidate,
	plan ExperimentPlan,
	trials []PairedTrial,
	reviews []NoveltyReview,
) (ExperimentReport, error) {
	if !candidate.Eligible || candidate.CandidateID == "" {
		return ExperimentReport{}, fmt.Errorf("arkea: experiment requires an eligible abstraction candidate")
	}
	if strings.TrimSpace(plan.ID) == "" || plan.CandidateID != candidate.CandidateID ||
		plan.CandidateCapabilityID == "" {
		return ExperimentReport{}, fmt.Errorf("arkea: experiment plan does not identify this candidate")
	}
	if len(plan.BaselineCapabilityIDs) == 0 || len(plan.HoldoutTaskIDs) < 3 {
		return ExperimentReport{}, fmt.Errorf("arkea: experiment requires a declared baseline and at least three holdout tasks")
	}
	if err := uniqueIDs("baseline capability", plan.BaselineCapabilityIDs); err != nil {
		return ExperimentReport{}, err
	}
	if err := uniqueIDs("development task", plan.DevelopmentTaskIDs); err != nil {
		return ExperimentReport{}, err
	}
	if err := uniqueIDs("holdout task", plan.HoldoutTaskIDs); err != nil {
		return ExperimentReport{}, err
	}
	if containsAny(plan.DevelopmentTaskIDs, plan.HoldoutTaskIDs) {
		return ExperimentReport{}, fmt.Errorf("arkea: development and holdout tasks must be disjoint")
	}
	if len(candidate.Descriptor.Capabilities) == 0 ||
		candidate.Descriptor.Capabilities[0].ID != plan.CandidateCapabilityID {
		return ExperimentReport{}, fmt.Errorf("arkea: plan capability does not match candidate descriptor")
	}

	sourceIDs := make([]string, 0, len(candidate.Sources))
	for _, source := range candidate.Sources {
		sourceIDs = append(sourceIDs, source.CapabilityID)
	}
	sourceIDs = uniqueSorted(sourceIDs)
	if len(sourceIDs) < 2 {
		return ExperimentReport{}, fmt.Errorf("arkea: candidate provenance does not contain two source capabilities")
	}
	if containsAll(sourceIDs, []string{plan.CandidateCapabilityID}) {
		return ExperimentReport{}, fmt.Errorf("arkea: candidate capability must differ from its source capabilities")
	}
	if !containsAll(plan.BaselineCapabilityIDs, sourceIDs) {
		return ExperimentReport{}, fmt.Errorf("arkea: baseline must expose every source capability used by the candidate")
	}

	trialByTask := make(map[string]PairedTrial, len(trials))
	for _, trial := range trials {
		taskID := trial.Baseline.TaskID
		if taskID == "" || taskID != trial.Candidate.TaskID ||
			trial.Baseline.InputDigest == "" || trial.Baseline.InputDigest != trial.Candidate.InputDigest ||
			trial.Baseline.BudgetProfileID == "" || trial.Baseline.BudgetProfileID != trial.Candidate.BudgetProfileID {
			return ExperimentReport{}, fmt.Errorf("arkea: paired trials must use the same task input and resource budget")
		}
		if _, exists := trialByTask[taskID]; exists {
			return ExperimentReport{}, fmt.Errorf("arkea: duplicate trial for task %q", taskID)
		}
		trialByTask[taskID] = trial
	}
	if len(trialByTask) != len(plan.HoldoutTaskIDs) {
		return ExperimentReport{}, fmt.Errorf("arkea: exactly one paired trial is required for every holdout task")
	}

	report := ExperimentReport{
		PlanID: plan.ID, CandidateID: candidate.CandidateID,
		Status: ExperimentSupported,
	}
	for _, taskID := range plan.HoldoutTaskIDs {
		trial, exists := trialByTask[taskID]
		if !exists {
			return ExperimentReport{}, fmt.Errorf("arkea: missing holdout trial %q", taskID)
		}
		if err := validateObservation(trial.Baseline); err != nil {
			return ExperimentReport{}, fmt.Errorf("arkea: baseline task %q: %w", taskID, err)
		}
		if err := validateObservation(trial.Candidate); err != nil {
			return ExperimentReport{}, fmt.Errorf("arkea: candidate task %q: %w", taskID, err)
		}
		if !usesOnly(trial.Baseline.UsedCapabilityIDs, plan.BaselineCapabilityIDs) ||
			!containsAll(trial.Baseline.UsedCapabilityIDs, plan.BaselineCapabilityIDs) {
			return ExperimentReport{}, fmt.Errorf("arkea: baseline task %q must use exactly its declared capabilities", taskID)
		}
		candidateCapabilities := append([]string{plan.CandidateCapabilityID}, sourceIDs...)
		if !usesOnly(trial.Candidate.UsedCapabilityIDs, candidateCapabilities) ||
			!containsAll(trial.Candidate.UsedCapabilityIDs, candidateCapabilities) {
			return ExperimentReport{}, fmt.Errorf("arkea: candidate task %q must record exactly the candidate and all source capabilities", taskID)
		}

		switch {
		case trial.Baseline.Value == per.ZyrionTrue:
			report.FailedTasks = append(report.FailedTasks, taskID)
		case trial.Baseline.Value == per.ZyrionIndeterminate:
			report.UnclearTasks = append(report.UnclearTasks, taskID)
		case trial.Candidate.Value == per.ZyrionFalse:
			report.FailedTasks = append(report.FailedTasks, taskID)
		case trial.Candidate.Value == per.ZyrionIndeterminate:
			report.UnclearTasks = append(report.UnclearTasks, taskID)
		default:
			report.PassedTasks = append(report.PassedTasks, taskID)
		}
	}
	sort.Strings(report.PassedTasks)
	sort.Strings(report.FailedTasks)
	sort.Strings(report.UnclearTasks)

	positiveReviews, negativeReview, unclearReview := 0, false, false
	seenReviewers := make(map[string]struct{})
	for _, review := range reviews {
		if strings.TrimSpace(review.ReviewerID) == "" || strings.TrimSpace(review.Rationale) == "" ||
			!review.Value.Valid() || len(uniqueSorted(review.EvidenceCIDs)) == 0 {
			return ExperimentReport{}, fmt.Errorf("arkea: novelty review requires reviewer, rationale, valid value, and evidence")
		}
		if !review.Independent {
			continue
		}
		if _, exists := seenReviewers[review.ReviewerID]; exists {
			return ExperimentReport{}, fmt.Errorf("arkea: duplicate independent reviewer %q", review.ReviewerID)
		}
		seenReviewers[review.ReviewerID] = struct{}{}
		switch review.Value {
		case per.ZyrionTrue:
			positiveReviews++
		case per.ZyrionFalse:
			negativeReview = true
		case per.ZyrionIndeterminate:
			unclearReview = true
		}
	}

	switch {
	case len(report.FailedTasks) > 0 || negativeReview:
		report.Status = ExperimentRejected
		report.Explanation = "The candidate did not demonstrate a consistent advantage over the original structure, or independent review rejected the novelty claim."
	case len(report.UnclearTasks) > 0 || unclearReview || positiveReviews < 2:
		report.Status = ExperimentInconclusive
		report.Explanation = "The evidence is incomplete or indeterminate; no claim of a new capability is supported."
	case len(report.PassedTasks) != len(plan.HoldoutTaskIDs):
		report.Status = ExperimentInconclusive
		report.Explanation = "Not every holdout task has a conclusive paired result."
	default:
		report.Status = ExperimentSupported
		report.Explanation = "The candidate outperformed the declared baseline on every holdout task and two independent reviews supported novelty. This supports only this bounded capability claim."
	}
	return report, nil
}

func validateObservation(observation TrialObservation) error {
	if observation.TaskID == "" || strings.TrimSpace(observation.InputDigest) == "" ||
		strings.TrimSpace(observation.BudgetProfileID) == "" || !observation.Value.Valid() ||
		strings.TrimSpace(observation.OutputDigest) == "" ||
		len(uniqueSorted(observation.UsedCapabilityIDs)) == 0 ||
		len(uniqueSorted(observation.EvidenceCIDs)) == 0 {
		return fmt.Errorf("observation requires task, valid outcome, output digest, used capabilities, and evidence")
	}
	if len(uniqueSorted(observation.UsedCapabilityIDs)) != len(observation.UsedCapabilityIDs) ||
		len(uniqueSorted(observation.EvidenceCIDs)) != len(observation.EvidenceCIDs) {
		return fmt.Errorf("observation contains duplicate references")
	}
	return nil
}

func containsAny(left, right []string) bool {
	set := make(map[string]struct{}, len(left))
	for _, value := range left {
		set[value] = struct{}{}
	}
	for _, value := range right {
		if _, exists := set[value]; exists {
			return true
		}
	}
	return false
}

func containsAll(values, required []string) bool {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		set[value] = struct{}{}
	}
	for _, value := range required {
		if _, exists := set[value]; !exists {
			return false
		}
	}
	return true
}

func usesOnly(values, allowed []string) bool {
	if len(values) == 0 {
		return false
	}
	return containsAll(allowed, values)
}
