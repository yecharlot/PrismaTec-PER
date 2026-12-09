// Mind coordinates observations, Core beliefs, Zyrion evaluation, and action proposals.
// It is deliberately pure: it cannot authorize, execute Gene, or mutate Entity memory.
package per

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// MindRule binds a versioned domain rule to the memory path it may propose to change.
type MindRule struct {
	Rule       ZyrionRule
	TargetPath string
}

// MindActionRequest is an auditable proposal. It is not a capability or authorization.
type MindActionRequest struct {
	RootCID         RootCID
	ExpectedVersion uint64
	RuleID          string
	TargetPath      string
	Value           string
	EvidenceCIDs    []string
}

// MindDisposition describes the cognitive result without implying execution authority.
type MindDisposition uint8

const (
	MindStopped MindDisposition = iota
	MindNeedsEvaluation
	MindProposedActions
)

// MindEvaluation is the pure output of one cognitive pass over an immutable snapshot.
type MindEvaluation struct {
	RootCID       RootCID
	ObservedVersion uint64
	BeliefValue     ZyrionValue
	Value         ZyrionValue
	Disposition     MindDisposition
	EvidenceCIDs  []string
	Fractal         ZyrionResolutionResult
	RuleResults     []ZyrionRuleResult
	Actions         []MindActionRequest
}

// MindOptions bounds optional fractal resolution. A nil evaluator leaves 2 unresolved.
type MindOptions struct {
	MaxFractalDepth int
	MaxFractalSteps int
	ResolveLevel    ZyrionLevelEvaluator
}

// EvaluateMind coordinates a set of PrismaTec-Core beliefs and PER rules.
// Every belief must belong to the same RootCID. Beliefs are adapted explicitly to
// PER's 0=False, 1=True, 2=Indeterminate profile and combined using Zyrion AND.
// Indeterminate may trigger bounded, self-similar resolution. Only a resolved True
// belief gate plus a True rule can produce an ActionRequest. No action is authorized,
// executed, or persisted here; callers must submit accepted work through PER policy
// and RequestTransition.
func EvaluateMind(ctx context.Context, snapshot Snapshot, beliefs []CoreBelief, rules []MindRule, options MindOptions) (MindEvaluation, error) {
	if ctx == nil || len(beliefs) == 0 {
		return MindEvaluation{}, fmt.Errorf("per: Mind requires context and at least one Core belief")
	}
	result := MindEvaluation{
		ObservedVersion: snapshot.Version,
		BeliefValue:     ZyrionTrue,
		Value:           ZyrionTrue,
		Disposition:     MindStopped,
	}
	var root RootCID
	evidenceSet := make(map[string]struct{})
	for index, belief := range beliefs {
		if err := ctx.Err(); err != nil {
			return MindEvaluation{}, fmt.Errorf("per: Mind observation canceled: %w", err)
		}
		if err := belief.Validate(); err != nil {
			return MindEvaluation{}, fmt.Errorf("per: Mind belief %d: %w", index, err)
		}
		if index == 0 {
			root = belief.RootCID
		} else if belief.RootCID != root {
			return MindEvaluation{}, fmt.Errorf("per: Mind cannot combine beliefs from different RootCID values")
		}
		value, err := belief.ToZyrion()
		if err != nil {
			return MindEvaluation{}, fmt.Errorf("per: adapt Core belief %d: %w", index, err)
		}
		result.BeliefValue, err = ZyrionAnd(result.BeliefValue, value)
		if err != nil {
			return MindEvaluation{}, err
		}
		for _, reference := range belief.Evidence {
			evidenceSet[reference.CID] = struct{}{}
		}
	}
	result.RootCID = root
	for cid := range evidenceSet {
		result.EvidenceCIDs = append(result.EvidenceCIDs, cid)
	}
	sort.Strings(result.EvidenceCIDs)
	result.Value = result.BeliefValue

	if result.Value == ZyrionIndeterminate && options.ResolveLevel != nil {
		beliefResolver := func(resolveCtx context.Context, request ZyrionResolutionRequest) (ZyrionValue, string, error) {
			request.Scope = "belief"
			return options.ResolveLevel(resolveCtx, request)
		}
		fractal, err := ResolveZyrionFractal(
			ctx,
			result.Value,
			options.MaxFractalDepth,
			options.MaxFractalSteps,
			result.EvidenceCIDs,
			beliefResolver,
		)
		if err != nil {
			return MindEvaluation{}, fmt.Errorf("per: Mind fractal resolution: %w", err)
		}
		result.Fractal = fractal
		result.Value = fractal.Value
	}

	if result.Value == ZyrionIndeterminate {
		result.Disposition = MindNeedsEvaluation
		return result, nil
	}
	if result.Value == ZyrionFalse {
		return result, nil
	}

	seenRules := make(map[string]struct{}, len(rules))
	needsRuleEvaluation := false
	for index, item := range rules {
		if err := ctx.Err(); err != nil {
			return MindEvaluation{}, fmt.Errorf("per: Mind rule evaluation canceled: %w", err)
		}
		if strings.TrimSpace(item.Rule.ID) == "" {
			return MindEvaluation{}, fmt.Errorf("per: Mind rule %d has no ID", index)
		}
		if _, exists := seenRules[item.Rule.ID]; exists {
			return MindEvaluation{}, fmt.Errorf("per: duplicate Mind rule ID %q", item.Rule.ID)
		}
		seenRules[item.Rule.ID] = struct{}{}
		ruleResult, err := EvaluateZyrionRule(item.Rule, item.TargetPath, snapshot)
		if err != nil {
			return MindEvaluation{}, fmt.Errorf("per: Mind rule %q: %w", item.Rule.ID, err)
		}
		if ruleResult.Value == ZyrionIndeterminate {
			fractal := ZyrionResolutionResult{Value: ZyrionIndeterminate}
			if options.ResolveLevel != nil {
				var resolveErr error
				ruleResolver := func(resolveCtx context.Context, request ZyrionResolutionRequest) (ZyrionValue, string, error) {
					request.Scope = "rule"
					request.RuleID = item.Rule.ID
					request.TargetPath = item.TargetPath
					return options.ResolveLevel(resolveCtx, request)
				}
				fractal, resolveErr = ResolveZyrionFractal(
					ctx,
					ruleResult.Value,
					options.MaxFractalDepth,
					options.MaxFractalSteps,
					result.EvidenceCIDs,
					ruleResolver,
				)
				if resolveErr != nil {
					return MindEvaluation{}, fmt.Errorf("per: Mind rule %q fractal resolution: %w", item.Rule.ID, resolveErr)
				}
			}
			ruleResult.Resolution = fractal
			ruleResult.Value = fractal.Value
			switch fractal.Value {
			case ZyrionTrue:
				ruleResult.Proposal = &ZyrionRuleProposal{
					RuleID: item.Rule.ID,
					Path: item.TargetPath,
					Value: item.Rule.ThenValue,
				}
			case ZyrionFalse:
				ruleResult.Proposal = nil
			case ZyrionIndeterminate:
				needsRuleEvaluation = true
			}
		}
		result.RuleResults = append(result.RuleResults, ruleResult)
		if ruleResult.Value != ZyrionTrue || ruleResult.Proposal == nil {
			continue
		}
		result.Actions = append(result.Actions, MindActionRequest{
			RootCID:         root,
			ExpectedVersion: snapshot.Version,
			RuleID:          ruleResult.Proposal.RuleID,
			TargetPath:      ruleResult.Proposal.Path,
			Value:           ruleResult.Proposal.Value,
			EvidenceCIDs:    append([]string(nil), result.EvidenceCIDs...),
		})
	}
	if len(result.Actions) > 0 {
		result.Disposition = MindProposedActions
	} else if needsRuleEvaluation {
		result.Disposition = MindNeedsEvaluation
	}
	return result, nil
}
