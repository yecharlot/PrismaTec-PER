package per

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestEvaluateZyrionExpandsWithSameRuleAndPropagatesTerminalValue(t *testing.T) {
	var calls []string
	rule := func(_ context.Context, frame ZyrionFrame) (ZyrionStep, error) {
		calls = append(calls, frame.Key)
		switch frame.Key {
		case "root":
			return ZyrionStep{Value: ZyrionIndeterminate, Next: &ZyrionFrame{Key: "level-1"}}, nil
		case "level-1":
			return ZyrionStep{Value: ZyrionIndeterminate, Next: &ZyrionFrame{Key: "level-2"}}, nil
		case "level-2":
			return ZyrionStep{Value: ZyrionTrue}, nil
		default:
			return ZyrionStep{}, fmt.Errorf("unexpected frame %q", frame.Key)
		}
	}
	result, err := EvaluateZyrion(context.Background(), ZyrionFrame{Key: "root"}, rule, ZyrionLimits{MaxDepth: 8, MaxSteps: 8})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Resolved || result.Value != ZyrionTrue {
		t.Fatalf("result = %#v, want resolved 1", result)
	}
	if len(result.Trace) != 3 || len(calls) != 3 {
		t.Fatalf("trace/calls = %d/%d, want 3/3", len(result.Trace), len(calls))
	}
	if calls[0] != "root" || calls[1] != "level-1" || calls[2] != "level-2" {
		t.Fatalf("rule was not reused in order: %#v", calls)
	}
}

func TestEvaluateZyrionPreservesTerminalFalse(t *testing.T) {
	result, err := EvaluateZyrion(context.Background(), ZyrionFrame{Key: "root"}, func(context.Context, ZyrionFrame) (ZyrionStep, error) {
		return ZyrionStep{Value: ZyrionFalse}, nil
	}, ZyrionLimits{MaxDepth: 2, MaxSteps: 2})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Resolved || result.Value != ZyrionFalse {
		t.Fatalf("result = %#v, want resolved 0", result)
	}
}

func TestEvaluateZyrionDoesNotCoerceUnresolvedState(t *testing.T) {
	result, err := EvaluateZyrion(context.Background(), ZyrionFrame{Key: "root"}, func(context.Context, ZyrionFrame) (ZyrionStep, error) {
		return ZyrionStep{Value: ZyrionIndeterminate}, nil
	}, ZyrionLimits{MaxDepth: 4, MaxSteps: 4})
	if !errors.Is(err, ErrZyrionMissingExpansion) {
		t.Fatalf("error = %v, want missing expansion", err)
	}
	if result.Value != ZyrionIndeterminate || result.Resolved {
		t.Fatalf("unresolved result was coerced: %#v", result)
	}
}

func TestEvaluateZyrionRejectsCycles(t *testing.T) {
	result, err := EvaluateZyrion(context.Background(), ZyrionFrame{Key: "same"}, func(context.Context, ZyrionFrame) (ZyrionStep, error) {
		return ZyrionStep{Value: ZyrionIndeterminate, Next: &ZyrionFrame{Key: "same"}}, nil
	}, ZyrionLimits{MaxDepth: 4, MaxSteps: 4})
	if !errors.Is(err, ErrZyrionCycle) || result.Resolved {
		t.Fatalf("result/error = %#v/%v, want cycle and unresolved", result, err)
	}
}

func TestEvaluateZyrionEnforcesDepthLimitWithoutCoercion(t *testing.T) {
	result, err := EvaluateZyrion(context.Background(), ZyrionFrame{Key: "0"}, func(_ context.Context, frame ZyrionFrame) (ZyrionStep, error) {
		next := ZyrionFrame{Key: frame.Key + "x"}
		return ZyrionStep{Value: ZyrionIndeterminate, Next: &next}, nil
	}, ZyrionLimits{MaxDepth: 2, MaxSteps: 10})
	if !errors.Is(err, ErrZyrionDepthLimit) || result.Value != ZyrionIndeterminate || result.Resolved {
		t.Fatalf("result/error = %#v/%v, want unresolved depth limit", result, err)
	}
}

func TestEvaluateZyrionRejectsInvalidAndInconsistentSteps(t *testing.T) {
	tests := []struct {
		name string
		step ZyrionStep
		want error
	}{
		{name: "invalid value", step: ZyrionStep{Value: ZyrionValue(3)}, want: ErrZyrionInvalidValue},
		{name: "terminal with child", step: ZyrionStep{Value: ZyrionTrue, Next: &ZyrionFrame{Key: "child"}}, want: ErrZyrionUnexpectedExpansion},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := EvaluateZyrion(context.Background(), ZyrionFrame{Key: "root"}, func(context.Context, ZyrionFrame) (ZyrionStep, error) {
				return test.step, nil
			}, ZyrionLimits{MaxDepth: 4, MaxSteps: 4})
			if !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
		})
	}
}

func TestEvaluateZyrionHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := EvaluateZyrion(ctx, ZyrionFrame{Key: "root"}, func(context.Context, ZyrionFrame) (ZyrionStep, error) {
		t.Fatal("rule called after cancellation")
		return ZyrionStep{}, nil
	}, ZyrionLimits{MaxDepth: 4, MaxSteps: 4})
	if !errors.Is(err, context.Canceled) || result.Resolved {
		t.Fatalf("result/error = %#v/%v, want canceled unresolved", result, err)
	}
}
