package arkea

import (
	"context"
	"fmt"
	"sort"
	"strings"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const (
	maxGraphRecursiveDepth = 12
	maxGraphRecursiveNodes = 128
)

type GraphRecursiveDecompositionOptions struct {
	MaxDepth             int `json:"max_depth"`
	MaxNodes             int `json:"max_nodes"`
	MaxCandidatesPerNeed int `json:"max_candidates_per_need"`
}

type GraphRecursiveDecompositionNode struct {
	Need     IntellectualNeed                   `json:"need"`
	Depth    int                                `json:"depth"`
	Proposal *GraphDecompositionProposal        `json:"proposal,omitempty"`
	Children []*GraphRecursiveDecompositionNode `json:"children,omitempty"`
	Reason   string                             `json:"reason,omitempty"`
}

type GraphRecursiveDecompositionPlan struct {
	ParentRootCID     per.RootCID                      `json:"parent_root_cid"`
	ParentVersion     uint64                           `json:"parent_version"`
	Root              *GraphRecursiveDecompositionNode `json:"root"`
	EvaluatedNodes    int                              `json:"evaluated_nodes"`
	Truncated         bool                             `json:"truncated"`
	DeferredNeedIDs   []string                         `json:"deferred_need_ids,omitempty"`
	UnresolvedNeedIDs []string                         `json:"unresolved_need_ids,omitempty"`
}

// PlanGraphRecursiveDecompositions repeatedly searches the same validated
// intellectual graph for subordinate capability compositions. It is a
// bounded proposal search: it never asserts that lexical matches are semantic
// proofs, and it records unresolved/deferred leaves rather than filling gaps.
func PlanGraphRecursiveDecompositions(ctx context.Context, graph IntellectualGraph, rootNeed IntellectualNeed, parentRootCID per.RootCID, parentVersion uint64, options GraphRecursiveDecompositionOptions) (GraphRecursiveDecompositionPlan, error) {
	if ctx == nil || options.MaxDepth < 1 || options.MaxDepth > maxGraphRecursiveDepth ||
		options.MaxNodes < 1 || options.MaxNodes > maxGraphRecursiveNodes ||
		options.MaxCandidatesPerNeed < 1 || options.MaxCandidatesPerNeed > maxGraphDecompositionCandidates {
		return GraphRecursiveDecompositionPlan{}, fmt.Errorf("arkea: invalid recursive graph decomposition budget")
	}
	if err := graph.Validate(); err != nil {
		return GraphRecursiveDecompositionPlan{}, fmt.Errorf("arkea: invalid intellectual graph: %w", err)
	}
	if err := validateIntellectualNeed(rootNeed); err != nil {
		return GraphRecursiveDecompositionPlan{}, err
	}
	if strings.TrimSpace(string(parentRootCID)) == "" {
		return GraphRecursiveDecompositionPlan{}, fmt.Errorf("arkea: parent RootCID is required")
	}

	plan := GraphRecursiveDecompositionPlan{ParentRootCID: parentRootCID, ParentVersion: parentVersion}
	var visit func(IntellectualNeed, int, map[string]struct{}) (*GraphRecursiveDecompositionNode, error)
	visit = func(need IntellectualNeed, depth int, ancestry map[string]struct{}) (*GraphRecursiveDecompositionNode, error) {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("arkea: recursive graph search canceled: %w", err)
		}
		node := &GraphRecursiveDecompositionNode{Need: cloneNeed(need), Depth: depth}
		plan.EvaluatedNodes++
		proposals, err := DiscoverGraphDecompositions(graph, need, parentRootCID, parentVersion, GraphDecompositionOptions{
			MaxCandidates: options.MaxCandidatesPerNeed,
		})
		if err != nil {
			return nil, err
		}
		var selected *GraphDecompositionProposal
		for i := range proposals {
			cyclic := false
			for _, component := range proposals[i].Components {
				if _, exists := ancestry[component.abstractionKey()]; exists {
					cyclic = true
					break
				}
			}
			if !cyclic {
				selected = &proposals[i]
				break
			}
		}
		if selected == nil {
			node.Reason = "no non-cyclic evidence-backed capability composition was found"
			plan.UnresolvedNeedIDs = append(plan.UnresolvedNeedIDs, need.ID)
			return node, nil
		}
		node.Proposal = selected
		if depth >= options.MaxDepth {
			node.Reason = "maximum recursive decomposition depth reached"
			plan.Truncated = true
			for _, component := range selected.Components {
				plan.DeferredNeedIDs = append(plan.DeferredNeedIDs, graphComponentNeed(need, component).ID)
			}
			return node, nil
		}

		// All sources selected together by a parent are ancestors of every child.
		// Excluding only the current child allows its sibling to be selected again
		// through another branch, creating a recursive self-reference.
		childAncestry := make(map[string]struct{}, len(ancestry)+len(selected.Components))
		for key := range ancestry {
			childAncestry[key] = struct{}{}
		}
		for _, selectedComponent := range selected.Components {
			childAncestry[selectedComponent.abstractionKey()] = struct{}{}
		}
		for _, component := range selected.Components {
			childNeed := graphComponentNeed(need, component)
			if plan.EvaluatedNodes >= options.MaxNodes {
				plan.Truncated = true
				plan.DeferredNeedIDs = append(plan.DeferredNeedIDs, childNeed.ID)
				continue
			}
			child, err := visit(childNeed, depth+1, childAncestry)
			if err != nil {
				return nil, err
			}
			node.Children = append(node.Children, child)
		}
		return node, nil
	}

	root, err := visit(rootNeed, 1, map[string]struct{}{})
	if err != nil {
		return GraphRecursiveDecompositionPlan{}, err
	}
	plan.Root = root
	plan.DeferredNeedIDs = uniqueSorted(plan.DeferredNeedIDs)
	plan.UnresolvedNeedIDs = uniqueSorted(plan.UnresolvedNeedIDs)
	sort.Strings(plan.DeferredNeedIDs)
	sort.Strings(plan.UnresolvedNeedIDs)
	return plan, nil
}
