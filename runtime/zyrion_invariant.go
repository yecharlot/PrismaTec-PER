package per

import "fmt"

var ErrZyrionInvariantRejected = fmt.Errorf("per: Zyrion invariant did not resolve to true")

// ZyrionTrueInvariant adapts a recursive Zyrion evaluation to the REP invariant
// contract. Only a resolved terminal value 1 satisfies the invariant. A value 0,
// unresolved 2, or evaluator error rejects the transition. The evaluator should be
// deterministic and side-effect free for safe recovery.
func ZyrionTrueInvariant(name string, evaluate func(Snapshot) (ZyrionResult, error)) Invariant {
	return func(snapshot Snapshot) error {
		if name == "" || evaluate == nil {
			return ErrInvalidProposal
		}
		result, err := evaluate(snapshot)
		if err != nil {
			return fmt.Errorf("%w: %s: %v", ErrZyrionInvariantRejected, name, err)
		}
		if !result.Resolved || result.Value != ZyrionTrue {
			return fmt.Errorf("%w: %s resolved=%t value=%s", ErrZyrionInvariantRejected, name, result.Resolved, result.Value)
		}
		return nil
	}
}
