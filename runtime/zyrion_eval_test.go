package per

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"testing"
)

func TestZyrionEvaluateOriginalATS001Inputs(t *testing.T) {
	tests := []struct {
		input any
		want  ZyrionValue
	}{
		{true, ZyrionTrue},
		{false, ZyrionFalse},
		{nil, ZyrionIndeterminate},
		{"true", ZyrionTrue},
		{"TRUE", ZyrionTrue},
		{"V", ZyrionTrue},
		{"yes", ZyrionTrue},
		{"si", ZyrionTrue},
		{"false", ZyrionFalse},
		{"FALSE", ZyrionFalse},
		{"F", ZyrionFalse},
		{"no", ZyrionFalse},
		{"unknown", ZyrionIndeterminate},
		{42, ZyrionIndeterminate},
	}
	for _, test := range tests {
		if got := ZyrionEvaluate(test.input); got != test.want {
			t.Errorf("ZyrionEvaluate(%#v)=%d, want %d", test.input, got, test.want)
		}
	}
}

func TestZyrionConditionComparators(t *testing.T) {
	snapshot := Snapshot{values: map[string]string{"stock": "12", "state": "ready", "active": "true", "unordered": "NaN", "infinite": "+Inf"}}
	tests := []struct {
		name      string
		condition ZyrionCondition
		want      ZyrionValue
	}{
		{"eq", ZyrionCondition{"stock", "eq", int64(12)}, ZyrionTrue},
		{"ne", ZyrionCondition{"stock", "ne", int64(10)}, ZyrionTrue},
		{"gt", ZyrionCondition{"stock", "gt", 10}, ZyrionTrue},
		{"gte", ZyrionCondition{"stock", "gte", 12}, ZyrionTrue},
		{"lt", ZyrionCondition{"stock", "lt", 15}, ZyrionTrue},
		{"lte", ZyrionCondition{"stock", "lte", 12}, ZyrionTrue},
		{"string eq", ZyrionCondition{"state", "eq", "ready"}, ZyrionTrue},
		{"bool eq", ZyrionCondition{"active", "eq", true}, ZyrionTrue},
		{"exists", ZyrionCondition{"stock", "exists", nil}, ZyrionTrue},
		{"missing", ZyrionCondition{"absent", "missing", nil}, ZyrionTrue},
		{"absent comparison", ZyrionCondition{"absent", "eq", "x"}, ZyrionIndeterminate},
		{"invalid numeric evidence", ZyrionCondition{"state", "gt", 2}, ZyrionIndeterminate},
		{"NaN stored evidence", ZyrionCondition{"unordered", "eq", float64(1)}, ZyrionIndeterminate},
		{"NaN expected evidence", ZyrionCondition{"stock", "eq", math.NaN()}, ZyrionIndeterminate},
		{"infinite stored evidence", ZyrionCondition{"infinite", "eq", float64(1)}, ZyrionIndeterminate},
		{"infinite expected evidence", ZyrionCondition{"stock", "eq", math.Inf(1)}, ZyrionIndeterminate},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := test.condition.Evaluate(snapshot)
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Fatalf("value=%d, want %d", got, test.want)
			}
		})
	}
	if _, err := (ZyrionCondition{Path: "stock", Operator: "approx", Expected: 12}).Evaluate(snapshot); err == nil {
		t.Fatal("unknown comparator was accepted")
	}
}

func TestZyrionRuleAllConditionsAndIndeterminateProposal(t *testing.T) {
	snapshot := Snapshot{values: map[string]string{"stock": "4"}}
	rule := ZyrionRule{ID: "restock", Conditions: []ZyrionCondition{
		{Path: "stock", Operator: "lt", Expected: 5},
		{Path: "warehouse", Operator: "eq", Expected: "open"},
	}, ThenValue: "order"}
	indeterminate := "review"
	rule.ThenOnIndeterminate = &indeterminate
	got, err := EvaluateZyrionRule(rule, "action", snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if got.Value != ZyrionIndeterminate {
		t.Fatalf("value=%d, want indeterminate", got.Value)
	}
	want := &ZyrionRuleProposal{RuleID: "restock", Path: "action", Value: "review"}
	if !reflect.DeepEqual(got.Proposal, want) {
		t.Fatalf("proposal=%#v, want %#v", got.Proposal, want)
	}
	if _, ok := snapshot.Value("action"); ok {
		t.Fatal("rule evaluation mutated snapshot")
	}
}

func TestZyrionMindDecisionMatchesOriginalBoundary(t *testing.T) {
	if got := ZyrionMindDecide(ZyrionTrue, false, ZyrionStopOnIndeterminate); got != ZyrionMindStop {
		t.Fatalf("true without Gene capability=%d, want stop", got)
	}
	if got := ZyrionMindDecide(ZyrionTrue, true, ZyrionStopOnIndeterminate); got != ZyrionMindExecuteGene {
		t.Fatalf("true with Gene capability=%d, want execute", got)
	}
	if got := ZyrionMindDecide(ZyrionIndeterminate, true, ZyrionStopOnIndeterminate); got != ZyrionMindStop {
		t.Fatalf("default indeterminate=%d, want stop", got)
	}
	if got := ZyrionMindDecide(ZyrionIndeterminate, true, ZyrionEscalateIndeterminate); got != ZyrionMindEvaluate {
		t.Fatalf("evaluate strategy=%d, want evaluate", got)
	}
	if got := ZyrionEvaluateIndeterminate(map[string]string{"evaluacion": "si"}, false); got != ZyrionMindStop {
		t.Fatalf("memory must not grant Gene capability, got %d", got)
	}
	if got := ZyrionEvaluateIndeterminate(map[string]string{"evaluacion": "si"}, true); got != ZyrionMindExecuteGene {
		t.Fatalf("explicit evaluation and capability=%d, want execute", got)
	}
}

func TestZyrionFractalResolutionIsBoundedAndTraceable(t *testing.T) {
	calls := 0
	evaluator := func(_ context.Context, request ZyrionResolutionRequest) (ZyrionValue, string, error) {
		calls++
		if request.Level != calls || request.Previous != ZyrionIndeterminate {
			t.Fatalf("unexpected request: %#v", request)
		}
		return ZyrionIndeterminate, "level-evidence", nil
	}
	got, err := ResolveZyrionFractal(context.Background(), ZyrionIndeterminate, 4, 2, []string{"root"}, evaluator)
	if err != nil {
		t.Fatal(err)
	}
	if got.Value != ZyrionIndeterminate || len(got.Steps) != 2 || calls != 2 {
		t.Fatalf("result=%#v calls=%d", got, calls)
	}
	if len(got.Steps) != 2 || got.Steps[1].Level != 2 {
		t.Fatalf("resolution trace=%#v", got.Steps)
	}
}

func TestZyrionFractalIndeterminateReentersSameRulesWithAccumulatedEvidence(t *testing.T) {
	calls := 0
	got, err := ResolveZyrionFractal(context.Background(), ZyrionIndeterminate, 4, 4, []string{"root"}, 
		func(_ context.Context, request ZyrionResolutionRequest) (ZyrionValue, string, error) {
			calls++
			if request.Level != calls {
				t.Fatalf("level=%d, want %d", request.Level, calls)
			}
			if len(request.Evidence) != calls {
				t.Fatalf("level %d evidence=%v, want accumulated evidence", request.Level, request.Evidence)
			}
			if request.Previous != ZyrionIndeterminate {
				t.Fatalf("previous=%v, want indeterminate sink trigger", request.Previous)
			}
			if calls < 3 {
				return ZyrionIndeterminate, fmt.Sprintf("evidence-%d", calls), nil
			}
			return ZyrionTrue, "resolved-at-level-3", nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if got.Value != ZyrionTrue || len(got.Steps) != 3 || calls != 3 {
		t.Fatalf("result=%#v calls=%d, want true after three self-similar levels", got, calls)
	}
}

func TestZyrionFractalResolutionStopsWhenDeterminate(t *testing.T) {
	got, err := ResolveZyrionFractal(context.Background(), ZyrionIndeterminate, 5, 5, nil,
		func(_ context.Context, request ZyrionResolutionRequest) (ZyrionValue, string, error) {
			return ZyrionTrue, "sufficient evidence", nil
		})
	if err != nil {
		t.Fatal(err)
	}
	if got.Value != ZyrionTrue || len(got.Steps) != 1 {
		t.Fatalf("result=%#v", got)
	}
}

func TestZyrionFractalRejectsInvalidAndCanceledRequests(t *testing.T) {
	evaluator := func(context.Context, ZyrionResolutionRequest) (ZyrionValue, string, error) {
		return ZyrionValue(3), "", nil
	}
	if _, err := ResolveZyrionFractal(context.Background(), ZyrionIndeterminate, 1, 1, nil, evaluator); err == nil {
		t.Fatal("invalid evaluator result was accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ResolveZyrionFractal(ctx, ZyrionIndeterminate, 1, 1, nil, evaluator); err == nil {
		t.Fatal("canceled resolution was accepted")
	}
}
