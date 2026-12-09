package per

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"time"
)

// AOSGeneEffect is the deliberately small, typed effect set currently supported
// by the PER AOS Gene adapter. New effects require an explicit runtime adapter.
type AOSGeneEffect string

const (
	AOSGeneSet    AOSGeneEffect = "set"
	AOSGeneDelete AOSGeneEffect = "delete"
)

// AOSGeneRegistration binds one provider contract endpoint to one concrete,
// bounded PER state operation. It is not an authorization grant.
type AOSGeneRegistration struct {
	ProviderOID string
	Contract    string
	Version     string
	Name        string
	TargetPath  string
	Effect      AOSGeneEffect
}

// AOSGeneRegistry is a concurrency-safe registry of explicitly installed
// operation adapters. Manifest declarations cannot register operations.
type AOSGeneRegistry struct {
	mu            sync.RWMutex
	registrations map[string]AOSGeneRegistration
}

func NewAOSGeneRegistry() *AOSGeneRegistry {
	return &AOSGeneRegistry{registrations: make(map[string]AOSGeneRegistration)}
}

func aosGeneRegistrationKey(provider, contract, version, name string) string {
	return provider + "\x00" + contract + "\x00" + version + "\x00" + name
}

// Register installs a concrete operation mapping. Duplicate keys fail closed.
func (registry *AOSGeneRegistry) Register(registration AOSGeneRegistration) error {
	if registry == nil || !validAOSText(registration.ProviderOID, 512) ||
		!validAOSText(registration.Contract, 256) || !validAOSVersion(registration.Version) ||
		!validAOSText(registration.Name, 256) || !validAOSText(registration.TargetPath, 512) ||
		(registration.Effect != AOSGeneSet && registration.Effect != AOSGeneDelete) {
		return ErrInvalidConfig
	}
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if registry.registrations == nil {
		registry.registrations = make(map[string]AOSGeneRegistration)
	}
	key := aosGeneRegistrationKey(registration.ProviderOID, registration.Contract, registration.Version, registration.Name)
	if _, exists := registry.registrations[key]; exists {
		return fmt.Errorf("%w: duplicate AOS Gene registration", ErrInvalidConfig)
	}
	registry.registrations[key] = registration
	return nil
}

func (registry *AOSGeneRegistry) lookup(provider, contract, version, name string) (AOSGeneRegistration, bool) {
	if registry == nil {
		return AOSGeneRegistration{}, false
	}
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	registration, exists := registry.registrations[aosGeneRegistrationKey(provider, contract, version, name)]
	return registration, exists
}

// AOSGeneOperation implements only the effect installed in the registry.
// It receives a draft, never Entity, persistence, network, or authority handles.
type AOSGeneOperation struct {
	registration AOSGeneRegistration
	action       MindActionRequest
}

var _ MindProposalOperation = AOSGeneOperation{}

func (operation AOSGeneOperation) MindProposal() MindActionRequest {
	return cloneMindAction(operation.action)
}

func (operation AOSGeneOperation) Apply(state *MutableState) error {
	if state == nil || operation.action.TargetPath != operation.registration.TargetPath {
		return ErrInvalidProposal
	}
	switch operation.registration.Effect {
	case AOSGeneSet:
		if operation.action.Value == "" {
			return ErrInvalidProposal
		}
		state.Set(operation.registration.TargetPath, operation.action.Value)
	case AOSGeneDelete:
		if operation.action.Value != "" {
			return ErrInvalidProposal
		}
		state.Delete(operation.registration.TargetPath)
	default:
		return ErrInvalidProposal
	}
	return nil
}

// AOSGenePlan is a prepared operation. It cannot commit until converted to a
// TransitionRequest and accepted by Entity.RequestTransition.
type AOSGenePlan struct {
	rootCID    RootCID
	version    uint64
	transitionID string
	registration AOSGeneRegistration
	action     MindActionRequest
	cognition  CognitiveRecord
}

// PrepareAOSGenePlan resolves the consumer's explicit contract binding, finds
// one installed provider operation, and binds it to exactly one Mind-approved
// action. Zyrion 2 (including unresolved rule-level 2) never produces a plan.
func PrepareAOSGenePlan(
	ctx context.Context,
	entity *Entity,
	manifest AOSManifest,
	registry *AOSGeneRegistry,
	consumerOID string,
	operationName string,
	evaluation MindEvaluation,
	beliefs []CoreBelief,
	transitionID string,
) (*AOSGenePlan, error) {
	return PrepareAOSGenePlanWithMindOptions(ctx, entity, manifest, registry, consumerOID,
		operationName, evaluation, MindOptions{}, beliefs, transitionID)
}

// PrepareAOSGenePlanWithMindOptions re-evaluates the committed manifest through
// native Mind/Zyrion and compares the result with the supplied evaluation. This
// prevents callers from fabricating a True MindEvaluation to authorize Gene.
func PrepareAOSGenePlanWithMindOptions(
	ctx context.Context,
	entity *Entity,
	manifest AOSManifest,
	registry *AOSGeneRegistry,
	consumerOID string,
	operationName string,
	evaluation MindEvaluation,
	options MindOptions,
	beliefs []CoreBelief,
	transitionID string,
) (*AOSGenePlan, error) {
	if ctx == nil || entity == nil || registry == nil || transitionID == "" ||
		!validAOSText(consumerOID, 512) || !validAOSText(operationName, 256) {
		return nil, ErrInvalidConfig
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := manifest.Validate(); err != nil {
		return nil, err
	}
	root := entity.Identity().RootCID
	snapshot := entity.Snapshot()
	if manifest.RootCID != root {
		return nil, ErrInvalidProposal
	}
	authoritativeEvaluation, err := EvaluateAOSManifestMind(ctx, snapshot, manifest, beliefs, options)
	if err != nil {
		return nil, fmt.Errorf("per: recompute AOS Mind evaluation: %w", err)
	}
	if !reflect.DeepEqual(evaluation, authoritativeEvaluation) ||
		authoritativeEvaluation.RootCID != root ||
		authoritativeEvaluation.ObservedVersion != snapshot.Version ||
		authoritativeEvaluation.Value != ZyrionTrue || authoritativeEvaluation.BeliefValue != ZyrionTrue ||
		authoritativeEvaluation.Disposition != MindProposedActions {
		return nil, ErrInvalidProposal
	}
	evaluation = authoritativeEvaluation

	// A caller-supplied manifest is not authoritative merely because it shares
	// RootCID. Gene may only execute against the exact immutable definition
	// currently committed by this entity.
	committedDefinitionCID := entity.AOSDefinitionCID()
	if committedDefinitionCID == "" {
		return nil, fmt.Errorf("%w: entity has no committed AOS definition", ErrInvalidProposal)
	}
	definitionStore, ok := entity.persister.(interface {
		GetAOSDefinitionBlock(context.Context, string) (AOSDefinitionBlock, error)
	})
	if !ok {
		return nil, ErrRecoveryUnavailable
	}
	committedDefinition, err := definitionStore.GetAOSDefinitionBlock(ctx, committedDefinitionCID)
	if err != nil {
		return nil, fmt.Errorf("per: load committed AOS definition: %w", err)
	}
	providedDefinitionCID, err := manifest.DefinitionCID()
	if err != nil {
		return nil, err
	}
	providedAssembly, err := AssembleAOSManifest(manifest)
	if err != nil {
		return nil, err
	}
	if committedDefinition.RootCID != root ||
		committedDefinition.EffectiveEntityVersion > snapshot.Version ||
		committedDefinition.DefinitionCID != providedDefinitionCID ||
		committedDefinition.AssemblyCID != providedAssembly.AssemblyCID {
		return nil, fmt.Errorf("%w: supplied AOS manifest is not the committed entity definition", ErrInvalidProposal)
	}

	// Only bindings inside the persisted, selected assembly are executable.
	// A declared-but-unassembled organism must not be activated through Gene.
	assembled := make(map[string]struct{}, len(providedAssembly.Organisms))
	for _, organism := range providedAssembly.Organisms {
		assembled[organism.OID] = struct{}{}
	}
	if _, selected := assembled[consumerOID]; !selected {
		return nil, fmt.Errorf("%w: consumer %s is not part of the committed AOS assembly", ErrInvalidProposal, consumerOID)
	}
	var registration AOSGeneRegistration
	bindingCount := 0
	for _, binding := range providedAssembly.Bindings {
		if binding.ConsumerOID != consumerOID {
			continue
		}
		candidate, exists := registry.lookup(binding.ProviderOID, binding.Contract, binding.Version, operationName)
		if !exists {
			continue
		}
		if registration.Name != "" {
			return nil, fmt.Errorf("%w: ambiguous AOS Gene operation binding", ErrInvalidProposal)
		}
		registration = candidate
		bindingCount++
	}
	if bindingCount != 1 {
		return nil, fmt.Errorf("%w: no unique installed Gene operation for consumer %s and operation %s", ErrInvalidProposal, consumerOID, operationName)
	}

	var accepted *MindActionRequest
	for index := range evaluation.Actions {
		action := evaluation.Actions[index]
		if action.RootCID != root || action.ExpectedVersion != snapshot.Version ||
			action.TargetPath != registration.TargetPath {
			continue
		}
		validEffect := (registration.Effect == AOSGeneSet && action.Value != "") ||
			(registration.Effect == AOSGeneDelete && action.Value == "")
		if !validEffect {
			continue
		}
		if accepted != nil {
			return nil, fmt.Errorf("%w: multiple Mind actions match AOS Gene operation", ErrInvalidProposal)
		}
		candidate := cloneMindAction(action)
		accepted = &candidate
	}
	if accepted == nil {
		return nil, fmt.Errorf("%w: no True Mind action matches registered AOS Gene operation", ErrInvalidProposal)
	}
	cognition, err := NewCognitiveRecord(transitionID, evaluation, beliefs, *accepted, time.Now().UTC())
	if err != nil {
		return nil, fmt.Errorf("per: record AOS Gene cognition: %w", err)
	}
	return &AOSGenePlan{
		rootCID: root, version: snapshot.Version, transitionID: transitionID,
		registration: registration, action: *accepted, cognition: cognition,
	}, nil
}

// TransitionRequest leaves actor and capability explicit. They are never read
// from AOS capabilities, contract declarations, or Gene registration metadata.
func (plan *AOSGenePlan) TransitionRequest(actorID, capability string) (TransitionRequest, error) {
	if plan == nil || actorID == "" || capability == "" || plan.rootCID == "" ||
		plan.transitionID == "" || plan.registration.Name == "" {
		return TransitionRequest{}, ErrInvalidProposal
	}
	return TransitionRequest{
		ID: plan.transitionID, ActorID: actorID, Capability: capability,
		ExpectedVersion: plan.version,
		Operation: AOSGeneOperation{registration: plan.registration, action: cloneMindAction(plan.action)},
		Cognition: cloneCognitiveRecord(&plan.cognition),
	}, nil
}
