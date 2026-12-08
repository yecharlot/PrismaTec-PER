package per

import (
	"context"
	"testing"
	"time"
)

func mindTestBelief(t *testing.T, root RootCID, value CoreEpistemicValue, payload string) CoreBelief {
	t.Helper()
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	evidenceCID, err := ContentCID([]byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	belief, err := NewCoreBelief(root, "shipment-1", "located_at", "warehouse-1", value,
		[]CoreEvidenceRef{{CID: evidenceCID, SourceKind: "test", SourceID: "mind-test", ObservedAt: now}}, now)
	if err != nil {
		t.Fatal(err)
	}
	return belief
}

func mindTestRule(id, path, value string) MindRule {
	return MindRule{
		Rule: ZyrionRule{
			ID:         id,
			Conditions: []ZyrionCondition{{Path: "status", Operator: "eq", Expected: "ready"}},
			ThenValue:  value,
		},
		TargetPath: path,
	}
}

func TestEvaluateMindProducesProposalWithoutExecutingIt(t *testing.T) {
	belief := mindTestBelief(t, "root-mind", CoreEpistemicAffirmed, "sensor confirms ready")
	snapshot := Snapshot{Version: 7, values: map[string]string{"status": "ready"}}
	result, err := EvaluateMind(context.Background(), snapshot, []CoreBelief{belief},
		[]MindRule{mindTestRule("mark-ready", "decision", "accepted")}, MindOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Value != ZyrionTrue || result.Disposition != MindProposedActions {
		t.Fatalf("Mind result = value %v disposition %v", result.Value, result.Disposition)
	}
	if len(result.Actions) != 1 {
		t.Fatalf("Mind produced %d actions, want 1", len(result.Actions))
	}
	action := result.Actions[0]
	if action.RootCID != "root-mind" || action.ExpectedVersion != 7 ||
		action.RuleID != "mark-ready" || action.TargetPath != "decision" || action.Value != "accepted" {
		t.Fatalf("unexpected action request: %+v", action)
	}
	if len(action.EvidenceCIDs) != 1 || action.EvidenceCIDs[0] != result.EvidenceCIDs[0] {
		t.Fatalf("action lost evidence references: %+v", action)
	}
	if got, _ := snapshot.Value("decision"); got != "" {
		t.Fatalf("Mind mutated snapshot: decision = %q", got)
	}
}

func TestEvaluateMindIndeterminateActivatesFractalAndKeepsSink(t *testing.T) {
	belief := mindTestBelief(t, "root-uncertain", CoreEpistemicUnknown, "incomplete observation")
	snapshot := Snapshot{Version: 3, values: map[string]string{"status": "ready"}}
	calls := 0
	result, err := EvaluateMind(context.Background(), snapshot, []CoreBelief{belief},
		[]MindRule{mindTestRule("must-not-run", "decision", "accepted")},
		MindOptions{MaxFractalDepth: 2, MaxFractalSteps: 2, ResolveLevel: func(_ context.Context, request ZyrionResolutionRequest) (ZyrionValue, string, error) {
			calls++
			if request.Level != calls || request.Previous != ZyrionIndeterminate {
				t.Fatalf("unexpected fractal request: %+v", request)
			}
			return ZyrionIndeterminate, "still-insufficient", nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || result.Value != ZyrionIndeterminate || result.Disposition != MindNeedsEvaluation {
		t.Fatalf("indeterminate sink not preserved: calls=%d result=%+v", calls, result)
	}
	if len(result.Actions) != 0 || len(result.RuleResults) != 0 {
		t.Fatalf("Mind emitted actions without resolution: %+v", result)
	}
}

func TestEvaluateMindResolvedUnknownStillRequiresTrueRule(t *testing.T) {
	belief := mindTestBelief(t, "root-resolved", CoreEpistemicUnknown, "secondary evidence")
	snapshot := Snapshot{Version: 4, values: map[string]string{"status": "not-ready"}}
	result, err := EvaluateMind(context.Background(), snapshot, []CoreBelief{belief},
		[]MindRule{mindTestRule("blocked-by-rule", "decision", "accepted")},
		MindOptions{MaxFractalDepth: 1, MaxFractalSteps: 1, ResolveLevel: func(_ context.Context, request ZyrionResolutionRequest) (ZyrionValue, string, error) {
			if request.Level != 1 {
				t.Fatalf("level = %d, want 1", request.Level)
			}
			return ZyrionTrue, "independent evidence resolves belief", nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Value != ZyrionTrue || len(result.RuleResults) != 1 || result.RuleResults[0].Value != ZyrionFalse {
		t.Fatalf("unexpected rule evaluation: %+v", result)
	}
	if len(result.Actions) != 0 || result.Disposition != MindStopped {
		t.Fatalf("Mind bypassed a false domain rule: %+v", result)
	}
}

func TestEvaluateMindRejectsMixedRootCIDAndDuplicateRules(t *testing.T) {
	first := mindTestBelief(t, "root-a", CoreEpistemicAffirmed, "first")
	second := mindTestBelief(t, "root-b", CoreEpistemicAffirmed, "second")
	if _, err := EvaluateMind(context.Background(), Snapshot{}, []CoreBelief{first, second}, nil, MindOptions{}); err == nil {
		t.Fatal("Mind combined beliefs from different organisms")
	}
	snapshot := Snapshot{Version: 1, values: map[string]string{"status": "ready"}}
	rule := mindTestRule("duplicate", "target", "value")
	if _, err := EvaluateMind(context.Background(), snapshot, []CoreBelief{first}, []MindRule{rule, rule}, MindOptions{}); err == nil {
		t.Fatal("Mind accepted duplicate rule identifiers")
	}
}

func TestEvaluateMindFalseBeliefStopsBeforeRules(t *testing.T) {
	belief := mindTestBelief(t, "root-false", CoreEpistemicNegated, "contradictory observation")
	snapshot := Snapshot{Version: 1, values: map[string]string{"status": "ready"}}
	result, err := EvaluateMind(context.Background(), snapshot, []CoreBelief{belief},
		[]MindRule{mindTestRule("must-not-run", "decision", "accepted")}, MindOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Value != ZyrionFalse || result.Disposition != MindStopped || len(result.RuleResults) != 0 || len(result.Actions) != 0 {
		t.Fatalf("false belief did not stop Mind: %+v", result)
	}
}

func TestEvaluateMindResolvedIndeterminateCanCreateCognitiveProposal(t *testing.T) {
	belief := mindTestBelief(t, "root-fractal-true", CoreEpistemicUnknown, "initially incomplete evidence")
	beliefs := []CoreBelief{belief}
	snapshot := Snapshot{Version: 9, values: map[string]string{"status": "ready"}}
	result, err := EvaluateMind(context.Background(), snapshot, beliefs,
		[]MindRule{mindTestRule("resolved-rule", "decision", "accepted")},
		MindOptions{MaxFractalDepth: 3, MaxFractalSteps: 3, ResolveLevel: func(_ context.Context, request ZyrionResolutionRequest) (ZyrionValue, string, error) {
			if request.Level != 1 || request.Previous != ZyrionIndeterminate {
				t.Fatalf("unexpected first fractal level: %+v", request)
			}
			return ZyrionTrue, "additional evidence resolves the unknown", nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if result.BeliefValue != ZyrionIndeterminate || result.Value != ZyrionTrue ||
		len(result.Fractal.Steps) != 1 || len(result.Actions) != 1 {
		t.Fatalf("resolved Indeterminate result lost its ternary trace or proposal: %+v", result)
	}
	record, err := NewCognitiveRecord("fractal-true-transition", result, beliefs, result.Actions[0], time.Now().UTC())
	if err != nil {
		t.Fatalf("persistable cognitive record rejected resolved Indeterminate: %v", err)
	}
	if record.Inference.BeliefValue != ZyrionIndeterminate || record.Inference.Fractal.Value != ZyrionTrue {
		t.Fatalf("cognitive record did not preserve fractal resolution: %+v", record.Inference)
	}
}

func TestEvaluateMindIndeterminateRuleActivatesBoundedFractalSink(t *testing.T) {
	belief := mindTestBelief(t, "root-rule-unknown", CoreEpistemicAffirmed, "organism identity confirmed")
	snapshot := Snapshot{Version: 11, values: map[string]string{}}
	indeterminateValue := "review"
	calls := 0
	result, err := EvaluateMind(context.Background(), snapshot, []CoreBelief{belief},
		[]MindRule{{
			Rule: ZyrionRule{
				ID:                  "stock-rule",
				Conditions:          []ZyrionCondition{{Path: "stock", Operator: "gt", Expected: int64(0)}},
				ThenValue:           "available",
				ThenOnIndeterminate: &indeterminateValue,
			},
			TargetPath: "status",
		}},
		MindOptions{
			MaxFractalDepth: 2,
			MaxFractalSteps: 2,
			ResolveLevel: func(_ context.Context, request ZyrionResolutionRequest) (ZyrionValue, string, error) {
				calls++
				if request.Level != calls || request.Previous != ZyrionIndeterminate ||
					request.Scope != "rule" || request.RuleID != "stock-rule" || request.TargetPath != "status" {
					t.Fatalf("unexpected rule fractal request: %+v", request)
				}
				return ZyrionIndeterminate, "evidence remains insufficient", nil
			},
		})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || result.Disposition != MindNeedsEvaluation || len(result.Actions) != 0 {
		t.Fatalf("rule uncertainty did not remain a bounded sink: calls=%d result=%+v", calls, result)
	}
	ruleResult := result.RuleResults[0]
	if ruleResult.Value != ZyrionIndeterminate || ruleResult.Resolution.Value != ZyrionIndeterminate ||
		len(ruleResult.Resolution.Steps) != 2 || ruleResult.Proposal == nil || ruleResult.Proposal.Value != "review" {
		t.Fatalf("indeterminate rule trace or branch was lost: %+v", ruleResult)
	}
}

func TestEvaluateMindResolvedAOSRuleUsesTrueBranchAndPersistsTrace(t *testing.T) {
	belief := mindTestBelief(t, "root-rule-resolved", CoreEpistemicAffirmed, "organism identity confirmed")
	snapshot := Snapshot{Version: 12, values: map[string]string{}}
	indeterminateValue := "review"
	result, err := EvaluateMind(context.Background(), snapshot, []CoreBelief{belief},
		[]MindRule{{
			Rule: ZyrionRule{
				ID:                  "stock-rule",
				Conditions:          []ZyrionCondition{{Path: "stock", Operator: "gt", Expected: int64(0)}},
				ThenValue:           "available",
				ThenOnIndeterminate: &indeterminateValue,
			},
			TargetPath: "status",
		}},
		MindOptions{
			MaxFractalDepth: 2,
			MaxFractalSteps: 2,
			ResolveLevel: func(_ context.Context, request ZyrionResolutionRequest) (ZyrionValue, string, error) {
				if request.Level != 1 || request.Previous != ZyrionIndeterminate ||
					request.Scope != "rule" || request.RuleID != "stock-rule" || request.TargetPath != "status" {
					t.Fatalf("unexpected resolution request: %+v", request)
				}
				return ZyrionTrue, "additional observation confirms positive stock", nil
			},
		})
	if err != nil {
		t.Fatal(err)
	}
	if result.Disposition != MindProposedActions || len(result.Actions) != 1 ||
		result.Actions[0].Value != "available" || result.RuleResults[0].Value != ZyrionTrue {
		t.Fatalf("resolved rule did not use its True branch: %+v", result)
	}
	record, err := NewCognitiveRecord("aos-rule-transition", result, []CoreBelief{belief}, result.Actions[0], time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if len(record.Inference.RuleResults[0].Resolution.Steps) != 1 ||
		record.Inference.RuleResults[0].Resolution.Steps[0].Evidence != "additional observation confirms positive stock" {
		t.Fatalf("cognitive record lost rule fractal trace: %+v", record.Inference.RuleResults[0])
	}
	cloned := cloneCognitiveRecord(&record)
	cloned.Inference.RuleResults[0].Resolution.Steps[0].Evidence = "mutated"
	if record.Inference.RuleResults[0].Resolution.Steps[0].Evidence != "additional observation confirms positive stock" {
		t.Fatal("cognitive clone shares mutable rule fractal trace")
	}
}
