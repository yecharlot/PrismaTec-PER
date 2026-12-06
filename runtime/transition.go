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

// TransitionRequest is a proposal, not a mutation or an authorization credential.
// ES: El runtime valida actor, capacidad, versión e invariantes antes de aceptar cambios.
// EN: The runtime validates actor, capability, version, and invariants before accepting changes.
type TransitionRequest struct {
	ID              string
	ActorID         string
	Capability      string
	ExpectedVersion uint64
	Operation       TransitionOperation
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
	Outbox        OutboxStore
	Invariants    []Invariant
}

// RequestTransition is the sole commit path and the Transition Engine entry point.
//
// ES: Ejecuta autenticación → autoridad/capacidad → versión → operación aislada →
// invariantes → evidencia causal → persistencia → replicación → commit. Ante cualquier
// fallo, memoria y versión locales no cambian. Si persiste y luego falla la réplica,
// el adaptador necesita idempotencia/reconciliación; este runtime todavía no implementa
// una outbox distribuida.
// EN: Executes authentication → authority/capability → version → isolated operation →
// invariants → causal evidence → atomic record+outbox persistence → local commit. On any failure,
// local memory and version remain unchanged. If persistence succeeds and replication
// then fails, the adapter needs idempotency/reconciliation; this runtime does not yet
// implement a distributed outbox.
func outboxMessageID(root RootCID, transitionID string) string {
	digest := sha256.Sum256([]byte(string(root) + "\\x00" + transitionID))
	return hex.EncodeToString(digest[:])
}

func (e *Entity) RequestTransition(ctx context.Context, request TransitionRequest) (Evidence, error) {
	if request.ID == "" || request.ActorID == "" || request.Capability == "" || request.Operation == nil {
		return Evidence{}, ErrInvalidProposal
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if err := e.authenticator.Authenticate(ctx, request.ActorID); err != nil {
		return Evidence{}, fmt.Errorf("per: actor authentication: %w", err)
	}
	if !e.authority.allows(request.ActorID, request.Capability) {
		return Evidence{}, ErrUnauthorized
	}
	if request.ExpectedVersion != e.version {
		return Evidence{}, ErrStaleVersion
	}
	if e.version == ^uint64(0) {
		return Evidence{}, ErrVersionExhausted
	}

	draft := &MutableState{values: clone(e.state)}
	if err := request.Operation.Apply(draft); err != nil {
		return Evidence{}, fmt.Errorf("per: execute transition: %w", err)
	}
	next := Snapshot{Version: e.version + 1, values: clone(draft.values)}
	for _, invariant := range e.invariants {
		if err := invariant(next); err != nil {
			return Evidence{}, fmt.Errorf("per: invariant rejected transition: %w", err)
		}
	}

	evidence, err := makeEvidence(e.identity.RootCID, request, e.version, next, e.previousEvidence)
	if err != nil {
		return Evidence{}, fmt.Errorf("per: create causal evidence: %w", err)
	}
	record := Record{Identity: e.identity, Snapshot: next, Evidence: evidence}
	if err := e.persister.Persist(ctx, record); err != nil {
		return Evidence{}, fmt.Errorf("per: persist transition: %w", err)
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
	e.history = append(e.history, evidence)
	return evidence, nil
}
