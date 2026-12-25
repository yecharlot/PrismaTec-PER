// Package per implements the Go reference runtime for Persistent Entities.
//
// ES: La implementación se divide por responsabilidades en archivos pequeños dentro
// del mismo paquete. Así Identity, Memory, Authority, Evidence y Transition Engine son
// fáciles de localizar, sin romper la encapsulación privada de Entity ni introducir
// capas y abstracciones que el modelo todavía no necesita.
//
// EN: The implementation is split by responsibility into small files in the same
// package. Identity, Memory, Authority, Evidence, and the Transition Engine are easy to
// find without breaking Entity's private encapsulation or adding layers and abstractions
// the model does not yet need.
package per

import (
	"fmt"
	"sync"
)

// Entity is a sovereign unit whose committed memory changes only through transitions.
//
// ES: Los campos que expresan continuidad permanecen privados. El mutex serializa
// propuestas concurrentes; snapshots e historial se copian al salir. Esta referencia
// inicial es local y no afirma resolver elección de líder ni conflictos distribuidos.
// EN: Continuity-bearing fields remain private. The mutex serializes concurrent
// proposals; snapshots and history are copied on read. This initial reference is local
// and does not claim to solve leader election or distributed conflicts.
type Entity struct {
	mu                       sync.Mutex
	identity                 Identity
	authority                Authority
	state                    map[string]string
	version                  uint64
	previousEvidence         string
	history                  []Evidence
	cognitiveHistory         []CognitiveRecord
	aosDefinitionCID         string
	authenticator            Authenticator
	requireSignedTransitions bool
	persister                Persister
	outbox                   OutboxStore
	invariants               []Invariant
}

// NewEntity creates an entity only when all trust and durability boundaries are explicit.
//
// ES: Valida identidad, adaptadores y estado inicial. Copia la memoria y las invariantes
// recibidas, de modo que el llamador no conserve una ruta mutable hacia la entidad.
// EN: Validates identity, adapters, and initial state. It copies memory and invariants
// so the caller does not retain a mutable path into the entity.
func NewEntity(config Config) (*Entity, error) {
	if config.Identity.RootCID == "" || config.Authenticator == nil || config.Persister == nil || config.Outbox == nil {
		return nil, ErrInvalidConfig
	}
	if _, ok := config.Persister.(AtomicOutboxPersister); !ok {
		return nil, ErrInvalidConfig
	}
	if !config.RequireSignedTransitions {
		if _, exists := config.Initial[RootAuthorityStateKey]; exists {
			return nil, ErrStrictAuthorityRequired
		}
	}
	if config.RequireSignedTransitions {
		if _, exists := config.Initial[RootAuthorityStateKey]; exists {
			return nil, ErrInvalidConfig
		}
		if _, ok := config.Authenticator.(TransitionProofAuthenticator); !ok {
			return nil, ErrInvalidConfig
		}
		if _, ok := config.Authenticator.(TrustedActorKeyResolver); !ok {
			return nil, ErrInvalidConfig
		}
	}

	state := clone(config.Initial)
	entity := &Entity{
		identity:                 config.Identity,
		authority:                config.Authority,
		state:                    state,
		authenticator:            config.Authenticator,
		requireSignedTransitions: config.RequireSignedTransitions,
		persister:                config.Persister,
		outbox:                   config.Outbox,
		invariants:               append([]Invariant(nil), config.Invariants...),
	}
	initial := Snapshot{Version: 0, values: clone(state)}
	for _, invariant := range entity.invariants {
		if err := invariant(initial); err != nil {
			return nil, fmt.Errorf("per: invalid initial state: %w", err)
		}
	}
	return entity, nil
}

// Snapshot returns an isolated read view of the latest committed entity state.
// ES: Las modificaciones posteriores sobre Data() nunca afectan al runtime.
// EN: Later modifications to Data() never affect the runtime.
func (e *Entity) Snapshot() Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	return Snapshot{Version: e.version, values: clone(e.state)}
}

// Identity returns the immutable identity tuple without conflating its three identifiers.
// ES: La tupla se copia por valor y no ofrece operación de cambio de identidad.
// EN: The tuple is returned by value and no identity-changing operation is provided.
func (e *Entity) Identity() Identity { return e.identity }

// History returns a copy of the committed causal evidence sequence.
// ES: Evidencia no confirmada nunca aparece en este historial.
// EN: Uncommitted evidence never appears in this history.
func (e *Entity) History() []Evidence {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]Evidence(nil), e.history...)
}

// CognitiveHistory returns defensive copies of the committed cognitive records.
// It contains only transitions that were explicitly bound to a Mind proposal.
func (e *Entity) CognitiveHistory() []CognitiveRecord {
	e.mu.Lock()
	defer e.mu.Unlock()
	history := make([]CognitiveRecord, len(e.cognitiveHistory))
	for i := range e.cognitiveHistory {
		history[i] = *cloneCognitiveRecord(&e.cognitiveHistory[i])
	}
	return history
}

// AOSDefinitionCID returns the latest committed declarative definition reference.
// An empty value means no AOS definition has been committed for this organism.
func (e *Entity) AOSDefinitionCID() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.aosDefinitionCID
}
