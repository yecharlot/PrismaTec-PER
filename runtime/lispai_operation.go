// ES: Adaptador de propuestas de memoria LISPAI al borrador aislado de PER.
// EN: Adapter from LISPAI memory proposals to PER's isolated transition draft.
package per

import (
	"fmt"
	"unicode/utf8"
)

const (
	maxLispMemoryProposals = 100_000
	maxLispMemoryKeyBytes  = 4 << 10
	maxLispMemoryValueBytes = 4 << 20
)

// LispMemoryOperation is an immutable, validated batch of LISPAI memory effects.
// It receives only MutableState; RequestTransition remains the sole commit path.
type LispMemoryOperation struct {
	proposals []LispProposal
}

var _ TransitionOperation = LispMemoryOperation{}

// NewLispMemoryOperation validates and defensively copies evaluated proposals.
// It does not authenticate, authorize, persist, or mutate an Entity.
func NewLispMemoryOperation(evaluation LispEvaluation) (LispMemoryOperation, error) {
	if len(evaluation.Proposals) == 0 || len(evaluation.Proposals) > maxLispMemoryProposals {
		return LispMemoryOperation{}, fmt.Errorf("%w: invalid LISPAI proposal count", ErrInvalidProposal)
	}
	proposals := make([]LispProposal, len(evaluation.Proposals))
	totalBytes := 0
	for index, proposal := range evaluation.Proposals {
		if proposal.Key == "" || len(proposal.Key) > maxLispMemoryKeyBytes || !utf8.ValidString(proposal.Key) {
			return LispMemoryOperation{}, fmt.Errorf("%w: invalid LISPAI memory key at proposal %d", ErrInvalidProposal, index)
		}
		totalBytes += len(proposal.Key)
		if totalBytes > maxLispMemoryValueBytes {
			return LispMemoryOperation{}, fmt.Errorf("%w: LISPAI memory batch exceeds byte limit", ErrInvalidProposal)
		}
		switch proposal.Kind {
		case LispProposalRemember:
			if proposal.Value == "" || len(proposal.Value) > maxLispMemoryValueBytes-totalBytes || !utf8.ValidString(proposal.Value) {
				return LispMemoryOperation{}, fmt.Errorf("%w: invalid LISPAI memory value at proposal %d", ErrInvalidProposal, index)
			}
			parsed, err := ParseLispValue(proposal.Value, LispParseOptions{
				MaxInputBytes: maxLispMemoryValueBytes,
				MaxTokenBytes: maxLispMemoryValueBytes,
			})
			if err != nil {
				return LispMemoryOperation{}, fmt.Errorf("%w: malformed LISPAI memory value at proposal %d: %v", ErrInvalidProposal, index, err)
			}
			canonical, err := FormatLispValue(parsed)
			if err != nil || canonical != proposal.Value {
				return LispMemoryOperation{}, fmt.Errorf("%w: non-canonical LISPAI memory value at proposal %d", ErrInvalidProposal, index)
			}
			totalBytes += len(proposal.Value)
		case LispProposalDelete:
			if proposal.Value != "" {
				return LispMemoryOperation{}, fmt.Errorf("%w: delete proposal carries a value", ErrInvalidProposal)
			}
		default:
			return LispMemoryOperation{}, fmt.Errorf("%w: unknown LISPAI proposal kind %d", ErrInvalidProposal, proposal.Kind)
		}
		if totalBytes > maxLispMemoryValueBytes {
			return LispMemoryOperation{}, fmt.Errorf("%w: LISPAI memory batch exceeds byte limit", ErrInvalidProposal)
		}
		proposals[index] = proposal
	}
	return LispMemoryOperation{proposals: proposals}, nil
}

// Apply replays the validated proposal sequence against the transition-local draft.
// Proposal order is preserved, so later writes/deletes to the same key take effect.
func (operation LispMemoryOperation) Apply(state *MutableState) error {
	if state == nil || len(operation.proposals) == 0 {
		return ErrInvalidProposal
	}
	for _, proposal := range operation.proposals {
		switch proposal.Kind {
		case LispProposalRemember:
			state.Set(proposal.Key, proposal.Value)
		case LispProposalDelete:
			state.Delete(proposal.Key)
		default:
			return ErrInvalidProposal
		}
	}
	return nil
}
