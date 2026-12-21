// ES: Este archivo concentra la propuesta y el único flujo de mutación. Mantener el
// Transition Engine separado del modelo de memoria facilita revisar el orden de las
// barreras sin diluir la regla de que RequestTransition es la única ruta de commit.
// EN: This file contains the proposal and sole mutation flow. Keeping the Transition
// Engine separate from the memory model makes its gate ordering easy to review without
// weakening the rule that RequestTransition is the only commit path.
package per

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// TransitionOperation contains domain execution over an isolated draft.
//
// ES: La operación implementa Gene: ejecuta una decisión dentro de una frontera
// controlada. No recibe Entity, persistencia ni replicación, por lo que no puede
// confirmar por sí sola una mutación.
// EN: The operation implements Gene: it executes a decision inside a controlled
// boundary. It receives no Entity, persistence, or replication handle, so it cannot
// commit a mutation by itself.
type TransitionOperation interface{ Apply(*MutableState) error }

// MindProposalOperation declares which Mind proposal a Gene operation implements.
// It lets the commit boundary verify that persisted cognition actually motivated
// the requested operation, without granting Mind authority to execute it.
type MindProposalOperation interface {
	TransitionOperation
	MindProposal() MindActionRequest
}

// MultiMindProposalOperation binds a single atomic Gene operation to every
// independently approved Mind action it applies.
type MultiMindProposalOperation interface {
	TransitionOperation
	MindProposals() []MindActionRequest
}

// TransitionRequest is a proposal, not a mutation or an authorization credential.
// ES: El runtime valida actor, capacidad, versión e invariantes antes de aceptar cambios.
// EN: The runtime validates actor, capability, version, and invariants before accepting changes.
type TransitionRequest struct {
	ID              string
	ActorID         string
	Capability      string
	ExpectedVersion uint64
	Operation       TransitionOperation
	Cognition       *CognitiveRecord
	AOSDefinition   *AOSManifest
	// ExpectedStateHash is the SHA-256 digest of the candidate state. Signed proposals
	// must include it so the owner signature authorizes the exact state to be committed.
	ExpectedStateHash string
	// AuthorizationSignature is an Ed25519 signature over TransitionSigningBytes.
	// It is required when Config.RequireSignedTransitions is enabled.
	AuthorizationSignature []byte `json:"-"`
}

// Invariant evaluates a candidate snapshot before it can become committed state.
// ES: Las invariantes pertenecen a la entidad y rechazan estados ilegítimos.
// EN: Invariants belong to the entity and reject illegitimate states.
type Invariant func(Snapshot) error

// Config declares the trust and durability boundaries required by an entity.
// ES: Los adaptadores son obligatorios para evitar que un runtime aparente durabilidad.
// EN: Adapters are required so the runtime cannot pretend to provide durability.
type Config struct {
	Identity      Identity
	Authority     Authority
	Initial       map[string]string
	Authenticator Authenticator
	Persister     Persister
	Outbox        OutboxStore
	Invariants    []Invariant
	// RequireSignedTransitions makes RootCID-scoped Ed25519 authorization mandatory.
	// Keep false only for explicitly legacy/test deployments during migration.
	RequireSignedTransitions bool
	// RootAuthorityAnchor pins the bootstrap record outside the entity history.
	RootAuthorityAnchor *RootAuthorityAnchor
	// AllowRootAuthorityBootstrapMigration permits recovery of a legacy prefix only
	// so an owner can append the explicit signed bootstrap transition.
	AllowRootAuthorityBootstrapMigration bool
}

// RequestTransition is the sole commit path and the Transition Engine entry point.
//
// ES: Ejecuta autenticación → autoridad/capacidad → versión → operación aislada →
// invariantes → evidencia causal → persistencia atómica de registro + outbox → commit local.
// La distribución ocurre después mediante leases y reintentos; la entrega es al menos una vez.
// EN: Executes authentication → authority/capability → version → isolated operation →
// invariants → causal evidence → atomic record+outbox persistence → local commit. On any failure,
// local memory and version remain unchanged. Delivery runs asynchronously through leased
// outbox messages with retries and at-least-once semantics.
func outboxMessageID(root RootCID, transitionID string) string {
	digest := sha256.Sum256(append(append([]byte(string(root)), 0), []byte(transitionID)...))
	return hex.EncodeToString(digest[:])
}

func (e *Entity) RequestTransition(ctx context.Context, request TransitionRequest) (Evidence, error) {
	if request.ID == "" || request.ActorID == "" || request.Capability == "" || request.Operation == nil {
		return Evidence{}, ErrInvalidProposal
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if !e.requireSignedTransitions {
		if _, hasAuthority := e.state[RootAuthorityStateKey]; hasAuthority {
			return Evidence{}, ErrStrictAuthorityRequired
		}
	}
	if err := e.authenticator.Authenticate(ctx, request.ActorID); err != nil {
		return Evidence{}, fmt.Errorf("per: actor authentication: %w", err)
	}
	var authorization *TransitionAuthorization
	if e.requireSignedTransitions || len(request.AuthorizationSignature) > 0 {
		verifier, ok := e.authenticator.(TransitionProofAuthenticator)
		if !ok || len(request.AuthorizationSignature) == 0 {
			return Evidence{}, ErrUnauthorized
		}
		proof, err := verifier.AuthenticateTransition(ctx, e.identity.RootCID, request)
		if err != nil {
			return Evidence{}, fmt.Errorf("per: transition authorization: %w", err)
		}
		authorization = &proof
	}
	if e.requireSignedTransitions {
		if err := authorizeRootAuthorityRequest(e.identity.RootCID, e.version, e.previousEvidence, request, e.state, e.authenticator); err != nil {
			return Evidence{}, fmt.Errorf("per: root authority rejected transition: %w", err)
		}
	} else if !e.authority.allows(request.ActorID, request.Capability) {
		return Evidence{}, ErrUnauthorized
	}
	if request.ExpectedVersion != e.version {
		return Evidence{}, ErrStaleVersion
	}
	if request.AOSDefinition != nil {
		if request.Capability != "aos:define" || request.AOSDefinition.RootCID != e.identity.RootCID {
			return Evidence{}, ErrUnauthorized
		}
	}
	if request.Cognition != nil {
		if err := request.Cognition.Validate(); err != nil {
			return Evidence{}, fmt.Errorf("per: invalid cognitive commit: %w", err)
		}
		if request.Cognition.RootCID != e.identity.RootCID ||
			request.Cognition.TransitionID != request.ID ||
			request.Cognition.ObservedVersion != e.version {
			return Evidence{}, ErrInvalidProposal
		}
		accepted := request.Cognition.AcceptedProposals
		if len(accepted) == 0 {
			accepted = []MindActionRequest{request.Cognition.AcceptedProposal}
		}
		if multi, ok := request.Operation.(MultiMindProposalOperation); ok {
			actions := multi.MindProposals()
			if len(actions) != len(accepted) {
				return Evidence{}, ErrInvalidProposal
			}
			for index := range actions {
				if !equalMindAction(actions[index], accepted[index]) {
					return Evidence{}, ErrInvalidProposal
				}
			}
		} else if single, ok := request.Operation.(MindProposalOperation); !ok ||
			len(accepted) != 1 || !equalMindAction(single.MindProposal(), accepted[0]) {
			return Evidence{}, ErrInvalidProposal
		}
	}
	if e.version == ^uint64(0) {
		return Evidence{}, ErrVersionExhausted
	}

	draft := &MutableState{values: clone(e.state)}
	if err := request.Operation.Apply(draft); err != nil {
		return Evidence{}, fmt.Errorf("per: execute transition: %w", err)
	}
	if !e.requireSignedTransitions {
		if _, createsAuthority := draft.values[RootAuthorityStateKey]; createsAuthority {
			return Evidence{}, ErrStrictAuthorityRequired
		}
	}
	if authorization != nil {
		stateJSON, err := json.Marshal(draft.values)
		if err != nil {
			return Evidence{}, fmt.Errorf("per: hash signed candidate state: %w", err)
		}
		stateDigest := sha256.Sum256(stateJSON)
		if hex.EncodeToString(stateDigest[:]) != authorization.ExpectedStateHash {
			return Evidence{}, ErrUnauthorized
		}
	}
	if err := validateANSOwnerTransition(e.identity.RootCID, e.version, request, e.state, draft.values); err != nil {
		return Evidence{}, fmt.Errorf("per: ANS owner authority transition: %w", err)
	}
	if e.requireSignedTransitions {
		if err := validateRootAuthorityMutation(e.identity.RootCID, e.version, e.previousEvidence, request, e.state, draft.values, e.authenticator); err != nil {
			return Evidence{}, fmt.Errorf("per: root authority mutation rejected: %w", err)
		}
	}
	next := Snapshot{Version: e.version + 1, values: clone(draft.values)}
	for _, invariant := range e.invariants {
		if err := invariant(next); err != nil {
			return Evidence{}, fmt.Errorf("per: invariant rejected transition: %w", err)
		}
	}

	authorizationDigest := ""
	if authorization != nil {
		authorizationDigest = authorization.PayloadDigest
	}
	evidence, err := makeEvidenceWithAuthorization(e.identity.RootCID, request, e.version, next, e.previousEvidence, authorizationDigest)
	if err != nil {
		return Evidence{}, fmt.Errorf("per: create causal evidence: %w", err)
	}
	record := Record{Identity: e.identity, Snapshot: next, Evidence: evidence, Authorization: authorization, Cognition: cloneCognitiveRecord(request.Cognition), AOSDefinitionCID: e.aosDefinitionCID}
	if request.AOSDefinition != nil {
		definition, err := NewAOSDefinitionBlock(*request.AOSDefinition, e.aosDefinitionCID, next.Version)
		if err != nil {
			return Evidence{}, fmt.Errorf("per: invalid AOS definition: %w", err)
		}
		definitionCID, err := definition.BlockCID()
		if err != nil {
			return Evidence{}, err
		}
		record.AOSDefinitionCID = definitionCID
		record.AOSDefinition = &definition
	}
	outboxID := outboxMessageID(e.identity.RootCID, request.ID)
	message := OutboxMessage{ID: outboxID, RootCID: e.identity.RootCID, TransitionID: request.ID, Sequence: next.Version, Record: record, CreatedAt: time.Now().UTC()}
	atomicPersister, ok := e.persister.(AtomicOutboxPersister)
	if !ok {
		return Evidence{}, ErrAtomicOutboxRequired
	}
	if err := atomicPersister.PersistWithOutbox(ctx, record, message); err != nil {
		return Evidence{}, fmt.Errorf("per: atomically persist transition and outbox: %w", err)
	}

	e.state, e.version, e.previousEvidence = clone(next.values), next.Version, evidence.Hash
	e.aosDefinitionCID = record.AOSDefinitionCID
	e.history = append(e.history, evidence)
	if record.Cognition != nil {
		e.cognitiveHistory = append(e.cognitiveHistory, *cloneCognitiveRecord(record.Cognition))
	}
	return evidence, nil
}
