package arkea

import (
	"context"
	"fmt"
	"sort"
	"strings"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const (
	maxRecursiveAbstractionDepth = 16
	maxRecursiveAbstractionNodes = 256
)

// RecursiveAbstractionNode is an explicitly decomposed intellectual need.
// Children are subordinate needs, not assumed truths or executable entities.
// A caller or bounded decomposition policy supplies the tree; ARKEA validates
// and evaluates it rather than claiming unrestricted semantic discovery.
type RecursiveAbstractionNode struct {
	Request  CandidateRequest           `json:"request"`
	Children []RecursiveAbstractionNode `json:"children,omitempty"`
}

// RecursiveAbstractionOptions bounds recursive expansion.
type RecursiveAbstractionOptions struct {
	MaxDepth int `json:"max_depth"`
	MaxNodes int `json:"max_nodes"`
}

// RecursiveAbstractionEntry is one provisional candidate in a recursive plan.
// ParentCandidateID records decomposition lineage only; it grants no authority
// and does not turn a candidate into a PER identity.
type RecursiveAbstractionEntry struct {
	NeedID            string               `json:"need_id"`
	ParentNeedID      string               `json:"parent_need_id,omitempty"`
	ParentCandidateID string               `json:"parent_candidate_id,omitempty"`
	Depth             int                  `json:"depth"`
	Candidate         AbstractionCandidate `json:"candidate"`
}

// RecursiveAbstractionAssessment summarizes all evaluated candidates.
// It never uses majority voting: one contradiction rejects the aggregate,
// and any indeterminate or deferred node keeps the aggregate indeterminate.
type RecursiveAbstractionAssessment struct {
	Value               per.ZyrionValue    `json:"value"`
	Decision            ValidationDecision `json:"decision"`
	EvaluatedCandidates int                `json:"evaluated_candidates"`
	EligibleCandidates  int                `json:"eligible_candidates"`
	Explanation         string             `json:"explanation"`
}

// RecursiveAbstractionPlan is a bounded, deterministic proposal tree.
// Truncated means at least one child was deferred by a resource bound.
type RecursiveAbstractionPlan struct {
	ParentRootCID string                         `json:"parent_root_cid"`
	ParentVersion uint64                         `json:"parent_version"`
	Entries       []RecursiveAbstractionEntry    `json:"entries"`
	Aggregate     RecursiveAbstractionAssessment `json:"aggregate"`
	Truncated     bool                           `json:"truncated"`
	DeferredNodes int                            `json:"deferred_nodes"`
}

// PlanRecursiveAbstractions evaluates a caller-supplied decomposition tree.
// Every node must independently prove structural insufficiency and validate
// its candidate. All nodes are bound to the same observed PER snapshot.
// The function is pure: it never commits candidates or mutates PER state.
func PlanRecursiveAbstractions(ctx context.Context, root RecursiveAbstractionNode, options RecursiveAbstractionOptions) (RecursiveAbstractionPlan, error) {
	if ctx == nil || options.MaxDepth < 1 || options.MaxDepth > maxRecursiveAbstractionDepth ||
		options.MaxNodes < 1 || options.MaxNodes > maxRecursiveAbstractionNodes {
		return RecursiveAbstractionPlan{}, fmt.Errorf("arkea: invalid recursive-abstraction context or budget")
	}
	rootCID := root.Request.ParentRootCID
	rootVersion := root.Request.ParentVersion
	if strings.TrimSpace(string(rootCID)) == "" {
		return RecursiveAbstractionPlan{}, fmt.Errorf("arkea: recursive abstraction requires a parent RootCID")
	}

	plan := RecursiveAbstractionPlan{ParentRootCID: string(rootCID), ParentVersion: rootVersion}
	seen := make(map[string]struct{})
	var visit func(RecursiveAbstractionNode, int, string, string) error
	visit = func(node RecursiveAbstractionNode, depth int, parentNeedID, parentCandidateID string) error {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("arkea: recursive abstraction canceled: %w", err)
		}
		if depth > options.MaxDepth {
			plan.Truncated = true
			plan.DeferredNodes += countRecursiveNodes(node)
			return nil
		}
		if len(plan.Entries) >= options.MaxNodes {
			plan.Truncated = true
			plan.DeferredNodes += countRecursiveNodes(node)
			return nil
		}
		request := node.Request
		if request.ParentRootCID != rootCID || request.ParentVersion != rootVersion {
			return fmt.Errorf("arkea: need %q is bound to a different PER snapshot", request.Need.ID)
		}
		needID := strings.TrimSpace(request.Need.ID)
		if needID == "" {
			return fmt.Errorf("arkea: recursive abstraction node has an empty need ID")
		}
		if _, exists := seen[needID]; exists {
			return fmt.Errorf("arkea: recursive abstraction contains duplicate or cyclic need ID %q", needID)
		}
		seen[needID] = struct{}{}

		candidate, err := GenerateCandidate(request)
		if err != nil {
			return fmt.Errorf("arkea: evaluate recursive need %q: %w", needID, err)
		}
		plan.Entries = append(plan.Entries, RecursiveAbstractionEntry{
			NeedID: needID, ParentNeedID: parentNeedID, ParentCandidateID: parentCandidateID,
			Depth: depth, Candidate: candidate,
		})

		children := append([]RecursiveAbstractionNode(nil), node.Children...)
		sort.Slice(children, func(i, j int) bool {
			return children[i].Request.Need.ID < children[j].Request.Need.ID
		})
		for _, child := range children {
			if len(plan.Entries) >= options.MaxNodes || depth >= options.MaxDepth {
				plan.Truncated = true
				plan.DeferredNodes += countRecursiveNodes(child)
				continue
			}
			if err := visit(child, depth+1, needID, candidate.CandidateID); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(root, 1, "", ""); err != nil {
		return RecursiveAbstractionPlan{}, err
	}
	plan.Aggregate = aggregateRecursiveAbstraction(plan.Entries, plan.Truncated)
	return plan, nil
}

func aggregateRecursiveAbstraction(entries []RecursiveAbstractionEntry, truncated bool) RecursiveAbstractionAssessment {
	report := RecursiveAbstractionAssessment{
		Value: per.ZyrionTrue, Decision: DecisionAccept,
		EvaluatedCandidates: len(entries),
		Explanation:         "Every evaluated candidate passed all three validation dimensions.",
	}
	for _, entry := range entries {
		if entry.Candidate.Eligible {
			report.EligibleCandidates++
		}
		if entry.Candidate.Validation.Value == per.ZyrionFalse {
			report.Value = per.ZyrionFalse
			report.Decision = DecisionCorrect
			report.Explanation = "At least one candidate was contradicted; the recursive plan cannot be accepted."
			return report
		}
		if entry.Candidate.Validation.Value == per.ZyrionIndeterminate || !entry.Candidate.Eligible {
			report.Value = per.ZyrionIndeterminate
			report.Decision = DecisionGatherEvidence
			report.Explanation = "At least one candidate remains indeterminate or ineligible; gather evidence before accepting the recursive plan."
		}
	}
	if truncated {
		report.Value = per.ZyrionIndeterminate
		report.Decision = DecisionGatherEvidence
		report.Explanation = "The plan was truncated by a resource bound; deferred nodes prevent aggregate acceptance."
	}
	return report
}

// countRecursiveNodes is iterative so even a deeply nested deferred subtree
// cannot exhaust the call stack while the planner reports its budget outcome.
func countRecursiveNodes(root RecursiveAbstractionNode) int {
	count := 0
	stack := []RecursiveAbstractionNode{root}
	for len(stack) > 0 {
		last := len(stack) - 1
		node := stack[last]
		stack = stack[:last]
		count++
		stack = append(stack, node.Children...)
	}
	return count
}
