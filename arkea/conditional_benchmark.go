package arkea

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// ConditionalPathTask is the input contract for the first executable ARKEA
// composition benchmark. It asks whether a relation is supported by a path
// whose individual edges carry Zyrion assessments.
type ConditionalPathTask struct {
	From  string          `json:"from"`
	To    string          `json:"to"`
	Facts []ReasoningFact `json:"facts"`
}

// ConditionalPathBenchmarkResult separates execution evidence from the
// novelty decision. With no independently authenticated reviewers, the
// experiment remains inconclusive even when the candidate solves every task.
type ConditionalPathBenchmarkResult struct {
	Trials []PairedTrial    `json:"trials"`
	Report ExperimentReport `json:"report"`
}

type directPathExecutor struct {
	sourceCapabilities []string
}

func (e directPathExecutor) Execute(_ context.Context, input []byte) (ExecutionResult, error) {
	var task ConditionalPathTask
	if err := json.Unmarshal(input, &task); err != nil {
		return ExecutionResult{}, fmt.Errorf("arkea: decode conditional path task: %w", err)
	}
	if err := validateConditionalPathTask(task); err != nil {
		return ExecutionResult{}, err
	}
	value := per.ZyrionIndeterminate
	evidence := make([]string, 0)
	for _, fact := range task.Facts {
		if fact.Statement.Subject == task.From && fact.Statement.Predicate == "connected-to" &&
			fact.Statement.Object == task.To {
			value = fact.Value
			evidence = append(evidence, fact.EvidenceCIDs...)
		}
	}
	output, err := json.Marshal(struct {
		From  string          `json:"from"`
		To    string          `json:"to"`
		Value per.ZyrionValue `json:"value"`
	}{task.From, task.To, value})
	if err != nil {
		return ExecutionResult{}, err
	}
	return ExecutionResult{Value: value, Output: output,
		UsedCapabilityIDs: append([]string(nil), e.sourceCapabilities...),
		EvidenceCIDs:      uniqueSorted(evidence)}, nil
}

type recursivePathExecutor struct {
	candidateCapability string
	sourceCapabilities  []string
}

func (e recursivePathExecutor) Execute(ctx context.Context, input []byte) (ExecutionResult, error) {
	var task ConditionalPathTask
	if err := json.Unmarshal(input, &task); err != nil {
		return ExecutionResult{}, fmt.Errorf("arkea: decode conditional path task: %w", err)
	}
	if err := validateConditionalPathTask(task); err != nil {
		return ExecutionResult{}, err
	}
	result, err := Reason(ctx, ReasoningRequest{
		RootCID:         "arkea:conditional-path-benchmark",
		ObservedVersion: 1,
		Facts:           task.Facts,
		Rules: []InferenceRule{{
			ID: "conditional-path:transitivity",
			Premises: []Pattern{
				{Subject: "$x", Predicate: "connected-to", Object: "$y"},
				{Subject: "$y", Predicate: "connected-to", Object: "$z"},
			},
			Conclusion: Pattern{Subject: "$x", Predicate: "connected-to", Object: "$z"},
		}},
		Options: ReasoningOptions{MaxRounds: 16, MaxDerivations: 2048, MaxEvaluations: 20000},
	})
	if err != nil {
		return ExecutionResult{}, err
	}
	value := per.ZyrionIndeterminate
	evidence := make([]string, 0)
	for _, fact := range result.Facts {
		if fact.Statement == (Statement{Subject: task.From, Predicate: "connected-to", Object: task.To}) {
			value = fact.Value
			evidence = append(evidence, fact.EvidenceCIDs...)
		}
	}
	output, err := json.Marshal(struct {
		From        string          `json:"from"`
		To          string          `json:"to"`
		Value       per.ZyrionValue `json:"value"`
		Derivations int             `json:"derivations"`
	}{task.From, task.To, value, len(result.Derivations)})
	if err != nil {
		return ExecutionResult{}, err
	}
	capabilities := append([]string{e.candidateCapability}, e.sourceCapabilities...)
	sort.Strings(capabilities)
	return ExecutionResult{Value: value, Output: output,
		UsedCapabilityIDs: capabilities, EvidenceCIDs: uniqueSorted(evidence)}, nil
}

// RunConditionalPathBenchmark executes a concrete baseline and a recursive
// composition against the same frozen tasks. The baseline recognizes direct
// relations and evaluates their Zyrion value; the candidate additionally
// applies recursive transitivity through the existing ARKEA reasoning engine.
// The benchmark is a bounded software experiment, not evidence of general
// intelligence or scientific novelty.
func RunConditionalPathBenchmark(
	ctx context.Context,
	candidate AbstractionCandidate,
	plan ExperimentPlan,
	tasks []ExperimentTask,
) (ConditionalPathBenchmarkResult, error) {
	if !candidate.Eligible || len(candidate.Sources) < 2 ||
		len(candidate.Descriptor.Capabilities) == 0 ||
		strings.TrimSpace(plan.CandidateCapabilityID) == "" {
		return ConditionalPathBenchmarkResult{}, fmt.Errorf("arkea: eligible candidate and two source capabilities are required")
	}
	sourceCapabilities := make([]string, 0, len(candidate.Sources))
	for _, source := range candidate.Sources {
		if strings.TrimSpace(source.CapabilityID) == "" {
			return ConditionalPathBenchmarkResult{}, fmt.Errorf("arkea: empty source capability")
		}
		sourceCapabilities = append(sourceCapabilities, source.CapabilityID)
	}
	sourceCapabilities = uniqueSorted(sourceCapabilities)
	if len(sourceCapabilities) < 2 {
		return ConditionalPathBenchmarkResult{}, fmt.Errorf("arkea: benchmark requires two distinct source capabilities")
	}
	if plan.CandidateID != candidate.CandidateID ||
		plan.CandidateCapabilityID != candidate.Descriptor.Capabilities[0].ID {
		return ConditionalPathBenchmarkResult{}, fmt.Errorf("arkea: benchmark plan does not match candidate identity and capability")
	}
	if !containsAll(plan.BaselineCapabilityIDs, sourceCapabilities) {
		return ConditionalPathBenchmarkResult{}, fmt.Errorf("arkea: baseline must declare all candidate source capabilities")
	}
	trials, err := RunPairedTrials(ctx, plan, tasks,
		directPathExecutor{sourceCapabilities: sourceCapabilities},
		recursivePathExecutor{candidateCapability: plan.CandidateCapabilityID, sourceCapabilities: sourceCapabilities})
	if err != nil {
		return ConditionalPathBenchmarkResult{}, err
	}
	report, err := EvaluateExperiment(candidate, plan, trials, nil)
	if err != nil {
		return ConditionalPathBenchmarkResult{}, err
	}
	return ConditionalPathBenchmarkResult{Trials: trials, Report: report}, nil
}

func validateConditionalPathTask(task ConditionalPathTask) error {
	if strings.TrimSpace(task.From) == "" || strings.TrimSpace(task.To) == "" || task.From == task.To ||
		len(task.Facts) == 0 {
		return fmt.Errorf("arkea: conditional path task requires distinct endpoints and relation facts")
	}
	seen := make(map[string]struct{}, len(task.Facts))
	for i, fact := range task.Facts {
		if err := validateFact(fact); err != nil {
			return fmt.Errorf("arkea: conditional path fact %d: %w", i, err)
		}
		if fact.Statement.Predicate != "connected-to" {
			return fmt.Errorf("arkea: conditional path benchmark accepts only connected-to relations")
		}
		key := statementKey(fact.Statement)
		if _, exists := seen[key]; exists {
			return fmt.Errorf("arkea: conditional path task contains duplicate relation %q", key)
		}
		seen[key] = struct{}{}
	}
	return nil
}
