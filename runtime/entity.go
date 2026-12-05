package per

import (
	"context"
	"fmt"
	"sync"
)

type pendingTransition struct {
	record Record
	actorID string
	capability string
	expectedVersion uint64
}

type Entity struct {
	mu               sync.Mutex
	identity         Identity
	authority        Authority
	state            map[string]string
	version          uint64
	previousEvidence string
	history          []Evidence
	transitionIDs    map[string]struct{}
	pending          *pendingTransition
	authenticator    Authenticator
	persister        Persister
	replicator       Replicator
	invariants       []Invariant
}

func NewEntity(config Config) (*Entity, error) {
	if config.Identity.RootCID == "" || config.Identity.NodeID == "" || config.Authenticator == nil || config.Persister == nil || config.Replicator == nil || config.Authority.OwnerID == "" {
		return nil, ErrInvalidConfig
	}
	if reader, ok := config.Persister.(RecordReader); ok {
		existing, err := reader.Load(context.Background(), config.Identity.RootCID)
		if err != nil { return nil, fmt.Errorf("per: inspect existing journal: %w", err) }
		if len(existing) != 0 { return nil, fmt.Errorf("per: entity journal already exists; use RecoverEntity") }
	}
	state := clone(config.Initial)
	initial := Snapshot{Version:0, values:clone(state)}
	for _, invariant := range config.Invariants {
		if err := invariant(initial); err != nil { return nil, fmt.Errorf("per: invalid initial state: %w", err) }
	}
	genesis, err := makeGenesis(config.Identity, config.Authority, initial)
	if err != nil { return nil, fmt.Errorf("per: create genesis: %w", err) }
	if err := config.Persister.Persist(context.Background(), genesis); err != nil {
		return nil, fmt.Errorf("per: persist genesis: %w", err)
	}
	if err := config.Replicator.Replicate(context.Background(), genesis); err != nil {
		return nil, fmt.Errorf("per: replicate genesis: %w", err)
	}
	return &Entity{
		identity:config.Identity, authority:config.Authority, state:state,
		authenticator:config.Authenticator, persister:config.Persister, replicator:config.Replicator,
		invariants:append([]Invariant(nil), config.Invariants...), transitionIDs:map[string]struct{}{"GENESIS":{}},
		previousEvidence:genesis.Evidence.Hash,
	}, nil
}

// RecoverEntity reconstructs an entity from a verified genesis record and causal journal.
// Authority is supplied by the caller but must match the authority fingerprint sealed at
// genesis; recovery never grants ownership to the process performing recovery.
func RecoverEntity(ctx context.Context, config Config, reader RecordReader) (*Entity, error) {
	if config.Identity.RootCID == "" || config.Identity.NodeID == "" || config.Authority.OwnerID == "" || config.Authenticator == nil || config.Persister == nil || config.Replicator == nil || reader == nil {
		return nil, ErrInvalidConfig
	}
	records, err := reader.Load(ctx, config.Identity.RootCID)
	if err != nil { return nil, fmt.Errorf("per: load entity journal: %w", err) }
	if len(records) == 0 || !records[0].Genesis { return nil, ErrInvalidJournal }
	genesis := records[0]
	if genesis.Identity.RootCID != config.Identity.RootCID || genesis.Identity.NodeID != config.Identity.NodeID { return nil, ErrIdentityMismatch }
	authorityHash, err := config.Authority.digest()
	if err != nil { return nil, err }
	if genesis.AuthorityHash != authorityHash { return nil, ErrAuthorityMismatch }
	if err := verifyRecord(genesis, "", 0, true); err != nil { return nil, err }
	for _, invariant := range config.Invariants {
		if err := invariant(genesis.Snapshot); err != nil { return nil, fmt.Errorf("%w: genesis invariant: %v", ErrInvalidJournal, err) }
	}
	entity := &Entity{
		identity:config.Identity, authority:config.Authority, state:genesis.Snapshot.Data(),
		version:0, previousEvidence:genesis.Evidence.Hash, authenticator:config.Authenticator,
		persister:config.Persister, replicator:config.Replicator,
		invariants:append([]Invariant(nil), config.Invariants...), transitionIDs:map[string]struct{}{"GENESIS":{}},
	}
	for _, record := range records[1:] {
		if record.Genesis || record.Identity.RootCID != entity.identity.RootCID || record.Identity.NodeID != entity.identity.NodeID || record.AuthorityHash != authorityHash {
			return nil, ErrInvalidJournal
		}
		if err := verifyRecord(record, entity.previousEvidence, entity.version, false); err != nil { return nil, err }
		for _, invariant := range entity.invariants {
			if err := invariant(record.Snapshot); err != nil { return nil, fmt.Errorf("%w: recovered invariant: %v", ErrInvalidJournal, err) }
		}
		id := record.Evidence.TransitionID
		if id == "" { return nil, ErrInvalidJournal }
		if _, exists := entity.transitionIDs[id]; exists { return nil, ErrInvalidJournal }
		entity.transitionIDs[id] = struct{}{}
		entity.state = record.Snapshot.Data()
		entity.version = record.Snapshot.Version
		entity.previousEvidence = record.Evidence.Hash
		entity.history = append(entity.history, record.Evidence)
	}
	return entity, nil
}

func verifyRecord(record Record, previous string, version uint64, genesis bool) error {
	e := record.Evidence
	if e.RootCID != record.Identity.RootCID || e.NodeID != record.Identity.NodeID || e.AuthorityHash != record.AuthorityHash ||
		e.FromVersion != version || e.PreviousHash != previous {
		return ErrInvalidJournal
	}
	if genesis {
		if e.TransitionID != "GENESIS" || e.ToVersion != 0 || record.Snapshot.Version != 0 || !record.Genesis {
			return ErrInvalidJournal
		}
	} else if e.TransitionID == "" || e.ToVersion != version+1 || record.Snapshot.Version != e.ToVersion {
		return ErrInvalidJournal
	}
	stateDigest, err := stateHash(record.Snapshot)
	if err != nil || stateDigest != e.StateHash { return ErrInvalidJournal }
	expected, err := evidenceHash(e)
	if err != nil || expected != e.Hash { return ErrInvalidJournal }
	return nil
}

func (e *Entity) Snapshot() Snapshot {
	e.mu.Lock(); defer e.mu.Unlock()
	return Snapshot{Version:e.version, values:clone(e.state)}
}

func (e *Entity) Identity() Identity { return e.identity }

func (e *Entity) History() []Evidence {
	e.mu.Lock(); defer e.mu.Unlock()
	return append([]Evidence(nil), e.history...)
}
