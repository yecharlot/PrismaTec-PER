// ES: Este puente conserva LISPAI como lenguaje simbólico y entrega sus propuestas
// a Mind/Zyrion antes de que Gene las aplique dentro de RequestTransition.
// EN: This bridge keeps LISPAI symbolic and routes every proposal through Mind/Zyrion
// before Gene applies the batch inside one RequestTransition.
package per

import (
	"context"
	"fmt"
	"time"
)

// LispGeneOptions bounds parsing/evaluation and supplies the explicit Mind rule set.
// The environment is fresh per plan; committed entity memory is read from one snapshot.
type LispGeneOptions struct {
	Parse    LispParseOptions
	Evaluate LispEvalOptions
	Mind     MindOptions
}

// LispGeneOperation applies an ordered batch of LISPAI memory proposals to one
// isolated transition draft. It has no Entity, store, authority, or network handle.
type LispGeneOperation struct {
	proposals []LispProposal
	actions   []MindActionRequest
}

var (
	_ MindProposalOperation      = LispGeneOperation{}
	_ MultiMindProposalOperation = LispGeneOperation{}
)

// MindProposal preserves the single-action interface for callers that inspect the
// primary action. The transition boundary uses MindProposals for the full batch.
func (operation LispGeneOperation) MindProposal() MindActionRequest {
	if len(operation.actions) == 0 {
		return MindActionRequest{}
	}
	return cloneMindAction(operation.actions[0])
}

// MindProposals returns a defensive copy of every action approved for this batch.
func (operation LispGeneOperation) MindProposals() []MindActionRequest {
	return cloneMindActions(operation.actions)
}

func (operation LispGeneOperation) Apply(state *MutableState) error {
	if state == nil || len(operation.proposals) == 0 || len(operation.proposals) != len(operation.actions) {
		return ErrInvalidProposal
	}
	for index, proposal := range operation.proposals {
		action := operation.actions[index]
		if proposal.Key == "" || action.TargetPath != proposal.Key {
			return ErrInvalidProposal
		}
		switch proposal.Kind {
		case LispProposalRemember:
			if proposal.Value == "" || action.Value != proposal.Value {
				return ErrInvalidProposal
			}
		case LispProposalDelete:
			if proposal.Value != "" || action.Value != "" {
				return ErrInvalidProposal
			}
		default:
			return ErrInvalidProposal
		}
	}
	// All proposals are validated before the isolated draft is changed.
	for _, proposal := range operation.proposals {
		switch proposal.Kind {
		case LispProposalRemember:
			state.Set(proposal.Key, proposal.Value)
		case LispProposalDelete:
			state.Delete(proposal.Key)
		}
	}
	return nil
}

// LispGenePlan is an immutable prepared bridge from an ordered LISPAI effect batch
// to independently Mind-approved Gene actions. It remains a proposal until commit.
type LispGenePlan struct {
	rootCID    RootCID
	version    uint64
	evaluation LispEvaluation
	proposals  []LispProposal
	actions    []MindActionRequest
	cognition  CognitiveRecord
}

// PrepareLispGenePlan parses and evaluates one LISPAI program against one committed
// snapshot. Every emitted memory effect must match a distinct True Mind/Zyrion action.
// All matched effects are later applied to one draft and persisted as one transition.
func PrepareLispGenePlan(
	ctx context.Context,
	entity *Entity,
	source string,
	beliefs []CoreBelief,
	rules []MindRule,
	transitionID string,
	options LispGeneOptions,
) (*LispGenePlan, error) {
	if ctx == nil || entity == nil || transitionID == "" {
		return nil, ErrInvalidConfig
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	snapshot := entity.Snapshot()
	form, err := ParseLispValue(source, options.Parse)
	if err != nil {
		return nil, fmt.Errorf("per: parse LISPAI gene program: %w", err)
	}
	evaluationOptions := options.Evaluate
	evaluationOptions.Memory = snapshot.Data()
	evaluation, err := EvaluateLisp(ctx, form, NewLispEnvironment(nil), evaluationOptions)
	if err != nil {
		return nil, fmt.Errorf("per: evaluate LISPAI gene program: %w", err)
	}
	if len(evaluation.Proposals) == 0 {
		return nil, fmt.Errorf("%w: LISPAI Gene plan has no memory proposals", ErrInvalidProposal)
	}
	mind, err := EvaluateMind(ctx, snapshot, beliefs, rules, options.Mind)
	if err != nil {
		return nil, fmt.Errorf("per: evaluate LISPAI proposal batch with Mind: %w", err)
	}
	if mind.Disposition != MindProposedActions || len(mind.Actions) == 0 {
		return nil, fmt.Errorf("%w: Mind did not approve Gene actions", ErrInvalidProposal)
	}

	used := make([]bool, len(mind.Actions))
	accepted := make([]MindActionRequest, 0, len(evaluation.Proposals))
	for proposalIndex, proposal := range evaluation.Proposals {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if proposal.Key == "" {
			return nil, fmt.Errorf("%w: LISPAI proposal %d has an empty target", ErrInvalidProposal, proposalIndex)
		}
		match := -1
		for actionIndex, action := range mind.Actions {
			if used[actionIndex] || action.RootCID != entity.Identity().RootCID ||
				action.ExpectedVersion != snapshot.Version || action.TargetPath != proposal.Key {
				continue
			}
			matches := false
			switch proposal.Kind {
			case LispProposalRemember:
				matches = proposal.Value != "" && action.Value == proposal.Value
			case LispProposalDelete:
				matches = proposal.Value == "" && action.Value == ""
			default:
				return nil, fmt.Errorf("%w: unknown LISPAI proposal kind %d", ErrInvalidProposal, proposal.Kind)
			}
			if !matches {
				continue
			}
			if match >= 0 {
				return nil, fmt.Errorf("%w: ambiguous Mind approval for LISPAI proposal %d", ErrInvalidProposal, proposalIndex)
			}
			match = actionIndex
		}
		if match < 0 {
			return nil, fmt.Errorf("%w: no distinct True Mind/Zyrion action matches LISPAI proposal %d", ErrInvalidProposal, proposalIndex)
		}
		used[match] = true
		accepted = append(accepted, cloneMindAction(mind.Actions[match]))
	}

	cognition, err := NewCognitiveRecordWithAcceptedProposals(transitionID, mind, beliefs, accepted, time.Now().UTC())
	if err != nil {
		return nil, fmt.Errorf("per: record LISPAI/Mind decision: %w", err)
	}
	return &LispGenePlan{
		rootCID: entity.Identity().RootCID, version: snapshot.Version,
		evaluation: evaluation,
		proposals: append([]LispProposal(nil), evaluation.Proposals...),
		actions: cloneMindActions(accepted),
		cognition: cognition,
	}, nil
}

// Evaluation returns the pure result produced by LISPAI. Its proposals are copies.
func (plan *LispGenePlan) Evaluation() LispEvaluation {
	if plan == nil {
		return LispEvaluation{}
	}
	return LispEvaluation{
		Value: plan.evaluation.Value,
		Proposals: append([]LispProposal(nil), plan.evaluation.Proposals...),
	}
}

// Proposal returns the first proposal for compatibility with single-effect callers.
func (plan *LispGenePlan) Proposal() LispProposal {
	if plan == nil || len(plan.proposals) == 0 {
		return LispProposal{}
	}
	return plan.proposals[0]
}

// Proposals returns every staged effect in evaluation order.
func (plan *LispGenePlan) Proposals() []LispProposal {
	if plan == nil {
		return nil
	}
	return append([]LispProposal(nil), plan.proposals...)
}

// Cognition returns a defensive copy of the persisted Mind decision record.
func (plan *LispGenePlan) Cognition() CognitiveRecord {
	if plan == nil {
		return CognitiveRecord{}
	}
	return *cloneCognitiveRecord(&plan.cognition)
}

// TransitionRequest binds the entire Gene batch and cognitive record to the normal
// PER commit boundary. Authentication, authority, version, invariants, atomic store,
// and outbox handling remain owned by Entity.
func (plan *LispGenePlan) TransitionRequest(actorID, capability string) (TransitionRequest, error) {
	if plan == nil || actorID == "" || capability == "" ||
		plan.rootCID == "" || plan.cognition.TransitionID == "" ||
		len(plan.proposals) == 0 || len(plan.proposals) != len(plan.actions) {
		return TransitionRequest{}, ErrInvalidProposal
	}
	return TransitionRequest{
		ID: plan.cognition.TransitionID, ActorID: actorID, Capability: capability,
		ExpectedVersion: plan.version,
		Operation: LispGeneOperation{
			proposals: append([]LispProposal(nil), plan.proposals...),
			actions: cloneMindActions(plan.actions),
		},
		Cognition: cloneCognitiveRecord(&plan.cognition),
	}, nil
}
