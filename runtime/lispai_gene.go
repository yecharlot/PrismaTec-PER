// ES: Este puente conserva LISPAI como lenguaje simbólico y entrega sus propuestas
// a Mind/Zyrion antes de que Gene las aplique dentro de RequestTransition.
// EN: This bridge keeps LISPAI as a symbolic language and routes its proposals through
// Mind/Zyrion before Gene applies them inside RequestTransition.
package per

import (
	"context"
	"fmt"
	"time"
)

// LispGeneOptions bounds parsing/evaluation and supplies the explicit Mind rule set.
// The environment is fresh per plan; committed entity memory is read from one snapshot.
type LispGeneOptions struct {
	Parse     LispParseOptions
	Evaluate  LispEvalOptions
	Mind      MindOptions
}

// LispGeneOperation is the Gene adapter for exactly one LISPAI memory proposal.
// It has no Entity, store, authority, or network handle and cannot commit by itself.
type LispGeneOperation struct {
	proposal LispProposal
	action   MindActionRequest
}

var _ MindProposalOperation = LispGeneOperation{}

func (operation LispGeneOperation) MindProposal() MindActionRequest {
	return cloneMindAction(operation.action)
}

func (operation LispGeneOperation) Apply(state *MutableState) error {
	if state == nil || operation.proposal.Key == "" ||
		operation.action.TargetPath != operation.proposal.Key {
		return ErrInvalidProposal
	}
	switch operation.proposal.Kind {
	case LispProposalRemember:
		if operation.proposal.Value == "" || operation.action.Value != operation.proposal.Value {
			return ErrInvalidProposal
		}
		state.Set(operation.proposal.Key, operation.proposal.Value)
	case LispProposalDelete:
		if operation.proposal.Value != "" || operation.action.Value != "" {
			return ErrInvalidProposal
		}
		state.Delete(operation.proposal.Key)
	default:
		return ErrInvalidProposal
	}
	return nil
}

// LispGenePlan is an immutable prepared bridge from one LISPAI effect to one
// Mind-approved Gene operation. It is still only a proposal until RequestTransition.
type LispGenePlan struct {
	rootCID   RootCID
	version   uint64
	evaluation LispEvaluation
	proposal  LispProposal
	action    MindActionRequest
	cognition CognitiveRecord
}

// PrepareLispGenePlan parses and evaluates one LISPAI program against a committed
// snapshot, asks Mind/Zyrion to approve its single memory proposal, and records the
// exact accepted proposal. Programs with multiple effects are rejected rather than
// silently committing only part of a sequence; submit them as separate transitions.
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
	if len(evaluation.Proposals) != 1 {
		return nil, fmt.Errorf("%w: LISPAI Gene plan requires exactly one memory proposal, got %d", ErrInvalidProposal, len(evaluation.Proposals))
	}
	proposal := evaluation.Proposals[0]
	mind, err := EvaluateMind(ctx, snapshot, beliefs, rules, options.Mind)
	if err != nil {
		return nil, fmt.Errorf("per: evaluate LISPAI proposal with Mind: %w", err)
	}
	if mind.Disposition != MindProposedActions || len(mind.Actions) == 0 {
		return nil, fmt.Errorf("%w: Mind did not approve a Gene action", ErrInvalidProposal)
	}

	var accepted *MindActionRequest
	for index := range mind.Actions {
		action := mind.Actions[index]
		if action.RootCID != entity.Identity().RootCID ||
			action.ExpectedVersion != snapshot.Version ||
			action.TargetPath != proposal.Key {
			continue
		}
		switch proposal.Kind {
		case LispProposalRemember:
			if action.Value == proposal.Value {
				if accepted != nil {
					return nil, fmt.Errorf("%w: ambiguous Mind approval for LISPAI proposal", ErrInvalidProposal)
				}
				candidate := cloneMindAction(action)
				accepted = &candidate
			}
		case LispProposalDelete:
			if action.Value == "" {
				if accepted != nil {
					return nil, fmt.Errorf("%w: ambiguous Mind approval for LISPAI deletion", ErrInvalidProposal)
				}
				candidate := cloneMindAction(action)
				accepted = &candidate
			}
		default:
			return nil, ErrInvalidProposal
		}
	}
	if accepted == nil {
		return nil, fmt.Errorf("%w: no True Mind/Zyrion action matches the LISPAI proposal", ErrInvalidProposal)
	}
	cognition, err := NewCognitiveRecord(transitionID, mind, beliefs, *accepted, time.Now().UTC())
	if err != nil {
		return nil, fmt.Errorf("per: record LISPAI/Mind decision: %w", err)
	}
	return &LispGenePlan{
		rootCID: entity.Identity().RootCID, version: snapshot.Version,
		evaluation: evaluation, proposal: proposal, action: *accepted,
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

// Proposal returns the one LISPAI memory effect selected by Mind.
func (plan *LispGenePlan) Proposal() LispProposal {
	if plan == nil {
		return LispProposal{}
	}
	return plan.proposal
}

// Cognition returns a defensive copy of the persisted Mind decision record.
func (plan *LispGenePlan) Cognition() CognitiveRecord {
	if plan == nil {
		return CognitiveRecord{}
	}
	return *cloneCognitiveRecord(&plan.cognition)
}

// TransitionRequest binds Gene and the cognitive record to the ordinary PER
// commit boundary. Authentication, authority, capability, version, invariants,
// atomic persistence, and outbox handling remain owned by Entity.
func (plan *LispGenePlan) TransitionRequest(actorID, capability string) (TransitionRequest, error) {
	if plan == nil || actorID == "" || capability == "" ||
		plan.rootCID == "" || plan.cognition.TransitionID == "" {
		return TransitionRequest{}, ErrInvalidProposal
	}
	return TransitionRequest{
		ID: plan.cognition.TransitionID, ActorID: actorID, Capability: capability,
		ExpectedVersion: plan.version,
		Operation: LispGeneOperation{proposal: plan.proposal, action: cloneMindAction(plan.action)},
		Cognition: cloneCognitiveRecord(&plan.cognition),
	}, nil
}
