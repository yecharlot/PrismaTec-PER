// Package per implements the first Go reference model for Persistent Entities.
//
// ES: El paquete mantiene la identidad y el estado confirmado privados. Una entidad
// solo evoluciona al completar RequestTransition; ni las propuestas ni los borradores
// reciben una referencia al estado confirmado. Los adaptadores de almacenamiento,
// autenticación y transporte son fronteras explícitas, no autoridades alternativas.
//
// EN: This package keeps identity and committed state private. An entity evolves only
// after RequestTransition completes; proposals and drafts never receive a reference to
// committed state. Storage, authentication, and transport adapters are explicit
// boundaries, not alternate authorities.
package per

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// Identity keeps conceptual identity, custody, and transport identity distinct.
//
// ES: RootCID nombra la continuidad conceptual; NodeID identifica quién custodia
// actualmente la entidad; PeerID identifica un extremo de transporte. Ninguno se
// deriva automáticamente de otro, porque hacerlo confundiría continuidad con ubicación.
//
// EN: RootCID names conceptual continuity; NodeID identifies the current custodian;
// PeerID identifies a transport endpoint. None is automatically derived from another,
// because doing so would conflate continuity with location.
type Identity struct {
	RootCID RootCID `json:"root_cid"`
	NodeID  NodeID  `json:"node_id"`
	PeerID  PeerID  `json:"peer_id"`
}

// RootCID is the stable conceptual identity of a persistent entity.
// ES: Permanece asociada a la entidad aunque cambien procesos, custodios o transportes.
// EN: It remains associated with the entity even when processes, custodians, or transports change.
type RootCID string

// NodeID identifies the node currently entrusted with custody of an entity.
// ES: Es una relación de custodia mutable, no la identidad de la entidad.
// EN: It is a mutable custody relationship, not the identity of the entity.
type NodeID string

// PeerID identifies a transport participant.
// ES: Sirve para comunicación y no constituye autoridad ni identidad conceptual.
// EN: It serves communication and is neither authority nor conceptual identity.
type PeerID string

// Snapshot is an immutable view: Data always returns a defensive copy.
//
// ES: Una instantánea permite leer memoria y versión sin entregar acceso de escritura.
// EN: A snapshot permits reading memory and version without granting write access.
type Snapshot struct {
	Version uint64          `json:"version"`
	values  map[string]string
}

// Data returns a copy of the snapshot's key/value memory.
// ES: Modificar el mapa retornado no modifica la entidad ni la instantánea.
// EN: Mutating the returned map changes neither the entity nor this snapshot.
func (s Snapshot) Data() map[string]string { return clone(s.values) }

// Value retrieves one value from the snapshot without exposing its backing map.
// ES: La lectura aislada evita que el consumidor pueda alterar memoria interna.
// EN: This isolated read prevents consumers from altering internal memory.
func (s Snapshot) Value(key string) (string, bool) { value, ok := s.values[key]; return value, ok }

// MutableState is a transition-local draft, never the entity's committed memory.
//
// ES: Solo existe durante una propuesta. Sus cambios se descartan ante cualquier error
// y se hacen visibles únicamente después de persistencia y replicación exitosas.
// EN: It exists only during a proposal. Its changes are discarded on any error and
// become visible only after successful persistence and replication.
type MutableState struct{ values map[string]string }

// Set writes into the isolated draft, not into committed entity memory.
// ES: No ofrece una ruta para escribir directamente en la entidad.
// EN: It provides no route for writing directly to the entity.
func (s *MutableState) Set(key, value string) { s.values[key] = value }

// Delete removes a key from the isolated draft.
// ES: La eliminación queda sujeta a las mismas verificaciones que cualquier cambio.
// EN: Deletion is subject to the same checks as every other change.
func (s *MutableState) Delete(key string) { delete(s.values, key) }

// Value reads from a transition-local draft.
// ES: Permite que la operación calcule cambios sin inspeccionar el estado confirmado.
// EN: It lets an operation calculate changes without inspecting committed state.
func (s *MutableState) Value(key string) (string, bool) { value, ok := s.values[key]; return value, ok }

// TransitionOperation contains domain execution over an isolated draft.
//
// ES: La operación implementa Gene: ejecuta una decisión dentro de una frontera
// controlada. No recibe Entity, persistencia ni replicación, por lo que no puede
// confirmar por sí sola una mutación.
// EN: The operation implements Gene: it executes a decision inside a controlled
// boundary. It receives no Entity, persistence, or replication handle, so it cannot
// commit a mutation by itself.
type TransitionOperation interface { Apply(*MutableState) error }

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

// Authority grants capabilities to named actors under the entity's authority.
// ES: La autoridad pertenece al modelo de la entidad; poseer un ID de actor no basta.
// EN: Authority belongs to the entity's model; possessing an actor ID is insufficient.
type Authority struct {
	OwnerID string
	grants  map[string]map[string]bool
}

// NewAuthority constructs an authority map and defensively copies all grants.
// ES: El propietario y las concesiones se mantienen diferenciados y no comparten mapas.
// EN: The owner and grants remain distinct and do not share caller-owned maps.
func NewAuthority(owner string, grants map[string][]string) Authority {
	copied := make(map[string]map[string]bool, len(grants))
	for actor, capabilities := range grants {
		copied[actor] = make(map[string]bool, len(capabilities))
		for _, capability := range capabilities { copied[actor][capability] = true }
	}
	return Authority{OwnerID: owner, grants: copied}
}

// allows reports whether an actor is owner or explicitly granted the capability.
func (a Authority) allows(actor, capability string) bool {
	if actor == a.OwnerID && a.OwnerID != "" { return true }
	return a.grants[actor][capability]
}

// Authenticator establishes that a proposal's actor is genuine.
// ES: La autenticación responde quién presenta la propuesta; no concede autoridad.
// EN: Authentication answers who submitted the proposal; it does not grant authority.
type Authenticator interface { Authenticate(context.Context, string) error }

// Invariant evaluates a candidate snapshot before it can become committed state.
// ES: Las invariantes pertenecen a la entidad y rechazan estados ilegítimos.
// EN: Invariants belong to the entity and reject illegitimate states.
type Invariant func(Snapshot) error

// Evidence is causal proof material linking one committed version to its predecessor.
// ES: El hash encadena identidad, propuesta, versiones, memoria y evidencia previa.
// EN: The hash links identity, proposal, versions, memory, and preceding evidence.
type Evidence struct {
	TransitionID string `json:"transition_id"`
	RootCID      RootCID `json:"root_cid"`
	ActorID      string `json:"actor_id"`
	FromVersion  uint64 `json:"from_version"`
	ToVersion    uint64 `json:"to_version"`
	PreviousHash string `json:"previous_hash,omitempty"`
	StateHash    string `json:"state_hash"`
	Hash         string `json:"hash"`
}

// Record is the durable/replicable unit produced by an accepted transition.
// ES: Agrupa instantánea y evidencia para que un adaptador no pierda su relación causal.
// EN: It groups snapshot and evidence so an adapter cannot lose their causal relationship.
type Record struct { Identity Identity `json:"identity"`; Snapshot Snapshot `json:"snapshot"`; Evidence Evidence `json:"evidence"` }

// Persister stores a transition record before the entity commits it locally.
// ES: Una implementación de producción debe ofrecer durabilidad e idempotencia.
// EN: A production implementation must provide durability and idempotency.
type Persister interface { Persist(context.Context, Record) error }

// Replicator propagates a transition record to the configured replication boundary.
// ES: La interfaz no implica consenso; la política de consistencia es responsabilidad del adaptador.
// EN: This interface does not imply consensus; consistency policy belongs to the adapter.
type Replicator interface { Replicate(context.Context, Record) error }

// Config declares the trust and durability boundaries required by an entity.
// ES: Los adaptadores son obligatorios para evitar que un runtime aparente durabilidad.
// EN: Adapters are required so the runtime cannot pretend to provide durability.
type Config struct {
	Identity Identity
	Authority Authority
	Initial map[string]string
	Authenticator Authenticator
	Persister Persister
	Replicator Replicator
	Invariants []Invariant
}

// Entity is a sovereign unit whose committed memory changes only through transitions.
//
// ES: Los campos que expresan continuidad permanecen privados. El mutex serializa
// propuestas concurrentes; snapshots e historial se copian al salir. Esta referencia
// inicial es local y no afirma resolver elección de líder ni conflictos distribuidos.
// EN: Continuity-bearing fields remain private. The mutex serializes concurrent
// proposals; snapshots and history are copied on read. This initial reference is local
// and does not claim to solve leader election or distributed conflicts.
type Entity struct {
	mu sync.Mutex
	identity Identity
	authority Authority
	state map[string]string
	version uint64
	previousEvidence string
	history []Evidence
	authenticator Authenticator
	persister Persister
	replicator Replicator
	invariants []Invariant
}

var (
	ErrInvalidConfig = errors.New("per: incomplete entity configuration")
	ErrUnauthorized = errors.New("per: actor lacks authority or capability")
	ErrStaleVersion = errors.New("per: expected version does not match current version")
	ErrInvalidProposal = errors.New("per: transition proposal is incomplete")
)

// NewEntity creates an entity only when all trust and durability boundaries are explicit.
// ES: Valida identidad, adaptadores y estado inicial; nunca entrega una referencia mutable.
// EN: It validates identity, adapters, and initial state; it never exposes mutable references.
func NewEntity(config Config) (*Entity, error) {
	if config.Identity.RootCID == "" || config.Authenticator == nil || config.Persister == nil || config.Replicator == nil { return nil, ErrInvalidConfig }
	state := clone(config.Initial)
	entity := &Entity{identity: config.Identity, authority: config.Authority, state: state, authenticator: config.Authenticator, persister: config.Persister, replicator: config.Replicator, invariants: append([]Invariant(nil), config.Invariants...)}
	initial := Snapshot{Version: 0, values: clone(state)}
	for _, invariant := range entity.invariants { if err := invariant(initial); err != nil { return nil, fmt.Errorf("per: invalid initial state: %w", err) } }
	return entity, nil
}

// RequestTransition is the sole commit path and the Transition Engine entry point.
//
// ES: Ejecuta autenticación → autoridad/capacidad → versión → invariantes → ejecución
// aislada → evidencia causal → persistencia → replicación → commit. Ante cualquier
// fallo, la memoria confirmada y su versión no cambian. Los adaptadores deben tratar
// TransitionID como clave idempotente: un fallo de replicación posterior a persistir
// requiere reconciliación/outbox en despliegues distribuidos.
// EN: Executes authentication → authority/capability → version → invariants → isolated
// execution → causal evidence → persistence → replication → commit. On any failure,
// committed memory and version remain unchanged. Adapters must treat TransitionID as
// an idempotency key: replication failure after persistence requires reconciliation/an
// outbox in distributed deployments.
func (e *Entity) RequestTransition(ctx context.Context, request TransitionRequest) (Evidence, error) {
	if request.ID == "" || request.ActorID == "" || request.Capability == "" || request.Operation == nil { return Evidence{}, ErrInvalidProposal }
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.authenticator.Authenticate(ctx, request.ActorID); err != nil { return Evidence{}, fmt.Errorf("per: actor authentication: %w", err) }
	if !e.authority.allows(request.ActorID, request.Capability) { return Evidence{}, ErrUnauthorized }
	if request.ExpectedVersion != e.version { return Evidence{}, ErrStaleVersion }
	draft := &MutableState{values: clone(e.state)}
	if err := request.Operation.Apply(draft); err != nil { return Evidence{}, fmt.Errorf("per: execute transition: %w", err) }
	next := Snapshot{Version: e.version + 1, values: clone(draft.values)}
	for _, invariant := range e.invariants { if err := invariant(next); err != nil { return Evidence{}, fmt.Errorf("per: invariant rejected transition: %w", err) } }
	evidence, err := makeEvidence(e.identity.RootCID, request, e.version, next, e.previousEvidence)
	if err != nil { return Evidence{}, fmt.Errorf("per: create causal evidence: %w", err) }
	record := Record{Identity: e.identity, Snapshot: next, Evidence: evidence}
	if err := e.persister.Persist(ctx, record); err != nil { return Evidence{}, fmt.Errorf("per: persist transition: %w", err) }
	if err := e.replicator.Replicate(ctx, record); err != nil { return Evidence{}, fmt.Errorf("per: replicate transition: %w", err) }
	e.state, e.version, e.previousEvidence = clone(next.values), next.Version, evidence.Hash
	e.history = append(e.history, evidence)
	return evidence, nil
}

// Snapshot returns an isolated read view of the latest committed entity state.
// ES: Las modificaciones posteriores sobre Data() nunca afectan al runtime.
// EN: Later modifications to Data() never affect the runtime.
func (e *Entity) Snapshot() Snapshot { e.mu.Lock(); defer e.mu.Unlock(); return Snapshot{Version: e.version, values: clone(e.state)} }

// Identity returns the immutable identity tuple without conflating its three identifiers.
// ES: La tupla se copia por valor y no ofrece operación de cambio de identidad.
// EN: The tuple is returned by value and no identity-changing operation is provided.
func (e *Entity) Identity() Identity { return e.identity }

// History returns a copy of the committed causal evidence sequence.
// ES: Evidencia no confirmada nunca aparece en este historial.
// EN: Uncommitted evidence never appears in this history.
func (e *Entity) History() []Evidence { e.mu.Lock(); defer e.mu.Unlock(); return append([]Evidence(nil), e.history...) }

func makeEvidence(root RootCID, request TransitionRequest, from uint64, next Snapshot, previous string) (Evidence, error) {
	stateBytes, err := json.Marshal(next.values)
	if err != nil { return Evidence{}, err }
	stateDigest := sha256.Sum256(stateBytes)
	evidence := Evidence{TransitionID: request.ID, RootCID: root, ActorID: request.ActorID, FromVersion: from, ToVersion: next.Version, PreviousHash: previous, StateHash: hex.EncodeToString(stateDigest[:])}
	canonical, err := json.Marshal(evidence)
	if err != nil { return Evidence{}, err }
	digest := sha256.Sum256(canonical)
	evidence.Hash = hex.EncodeToString(digest[:])
	return evidence, nil
}

func clone(values map[string]string) map[string]string {
	copied := make(map[string]string, len(values))
	for key, value := range values { copied[key] = value }
	return copied
}

// SortedKeys is a convenience for deterministic domain-level inspection.
// ES: No concede acceso de escritura y ordena claves para reportes reproducibles.
// EN: It grants no write access and sorts keys for reproducible reports.
func (s Snapshot) SortedKeys() []string { keys := make([]string, 0, len(s.values)); for key := range s.values { keys = append(keys, key) }; sort.Strings(keys); return keys }
