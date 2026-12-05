package per

import (
	"context"
	"errors"
	"fmt"
)

type ZyrionValue uint8

const (
	ZyrionFalse ZyrionValue = iota
	ZyrionTrue
	ZyrionIndeterminate
)

var (
	ErrZyrionInvalidValue = errors.New("per: invalid Zyrion value")
	ErrZyrionMissingExpansion = errors.New("per: Zyrion value 2 requires a next-level expansion")
	ErrZyrionUnexpectedExpansion = errors.New("per: terminal Zyrion value cannot carry a next-level expansion")
	ErrZyrionCycle = errors.New("per: Zyrion expansion cycle detected")
	ErrZyrionDepthLimit = errors.New("per: Zyrion maximum depth reached")
	ErrZyrionStepLimit = errors.New("per: Zyrion maximum evaluation count reached")
)

func (v ZyrionValue) Valid() bool {
	return v == ZyrionFalse || v == ZyrionTrue || v == ZyrionIndeterminate
}

func (v ZyrionValue) String() string {
	switch v {
	case ZyrionFalse:
		return "0"
	case ZyrionTrue:
		return "1"
	case ZyrionIndeterminate:
		return "2"
	default:
		return fmt.Sprintf("ZyrionValue(%d)", v)
	}
}

// ZyrionFrame is one level of a recursively evaluated problem.
// Key must uniquely identify a frame along one expansion path.
type ZyrionFrame struct {
	Key   string
	Input any
}

// ZyrionStep is the result of applying the same rule to one frame.
// Value 2 requires Next; values 0 and 1 are terminal and must not carry Next.
type ZyrionStep struct {
	Value ZyrionValue
	Next  *ZyrionFrame
}

// ZyrionRule is reused unchanged at every fractal level.
type ZyrionRule func(context.Context, ZyrionFrame) (ZyrionStep, error)

type ZyrionLimits struct {
	MaxDepth int
	MaxSteps int
}

type ZyrionTraceEntry struct {
	Depth int
	Key   string
	Value ZyrionValue
}

type ZyrionResult struct {
	Value    ZyrionValue
	Resolved bool
	Trace    []ZyrionTraceEntry
}

// EvaluateZyrion repeatedly applies the same rule. A value of 2 opens a child
// frame; the terminal 0/1 result is propagated as the resolved result. Limits,
// cancellation, malformed expansions, and cycles fail closed without coercing 2.
func EvaluateZyrion(ctx context.Context, root ZyrionFrame, rule ZyrionRule, limits ZyrionLimits) (ZyrionResult, error) {
	if ctx == nil || rule == nil || root.Key == "" || limits.MaxDepth < 1 || limits.MaxSteps < 1 {
		return ZyrionResult{}, ErrInvalidProposal
	}
	visited := make(map[string]struct{})
	trace := make([]ZyrionTraceEntry, 0)
	frame := root
	for depth := 0; ; depth++ {
		if err := ctx.Err(); err != nil {
			return ZyrionResult{Value: ZyrionIndeterminate, Trace: trace}, err
		}
		if depth >= limits.MaxDepth {
			return ZyrionResult{Value: ZyrionIndeterminate, Trace: trace}, ErrZyrionDepthLimit
		}
		if len(trace) >= limits.MaxSteps {
			return ZyrionResult{Value: ZyrionIndeterminate, Trace: trace}, ErrZyrionStepLimit
		}
		if frame.Key == "" {
			return ZyrionResult{Value: ZyrionIndeterminate, Trace: trace}, ErrZyrionMissingExpansion
		}
		if _, exists := visited[frame.Key]; exists {
			return ZyrionResult{Value: ZyrionIndeterminate, Trace: trace}, ErrZyrionCycle
		}
		visited[frame.Key] = struct{}{}
		step, err := rule(ctx, frame)
		if err != nil {
			return ZyrionResult{Value: ZyrionIndeterminate, Trace: trace}, err
		}
		if !step.Value.Valid() {
			return ZyrionResult{Value: ZyrionIndeterminate, Trace: trace}, ErrZyrionInvalidValue
		}
		trace = append(trace, ZyrionTraceEntry{Depth: depth, Key: frame.Key, Value: step.Value})
		if step.Value != ZyrionIndeterminate {
			if step.Next != nil {
				return ZyrionResult{Value: ZyrionIndeterminate, Trace: trace}, ErrZyrionUnexpectedExpansion
			}
			return ZyrionResult{Value: step.Value, Resolved: true, Trace: trace}, nil
		}
		if step.Next == nil {
			return ZyrionResult{Value: ZyrionIndeterminate, Trace: trace}, ErrZyrionMissingExpansion
		}
		frame = *step.Next
	}
}
