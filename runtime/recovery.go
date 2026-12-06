package per

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// RecordLoader loads a complete, ordered entity history from durable storage.
type RecordLoader interface {
	LoadRecords(context.Context, RootCID) ([]Record, error)
}

// RecoverEntity reconstructs committed memory and causal history from durable records.
// The configured persister must also implement RecordLoader. Pending outbox messages
// remain in the same durable store and can be dispatched after this process restarts.
func RecoverEntity(ctx context.Context, config Config) (*Entity, error) {
	loader, ok := config.Persister.(RecordLoader)
	if !ok {
		return nil, ErrRecoveryUnavailable
	}
	records, err := loader.LoadRecords(ctx, config.Identity.RootCID)
	if err != nil {
		return nil, fmt.Errorf("per: load entity history: %w", err)
	}
	entity, err := NewEntity(config)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return entity, nil
	}

	history := make([]Evidence, 0, len(records))
	var previous string
	var identity Identity
	for index, record := range records {
		expectedVersion := uint64(index + 1)
		if record.Identity.RootCID != config.Identity.RootCID ||
			record.Snapshot.Version != expectedVersion ||
			record.Evidence.RootCID != config.Identity.RootCID ||
			record.Evidence.ToVersion != expectedVersion ||
			record.Evidence.FromVersion != expectedVersion-1 ||
			record.Evidence.PreviousHash != previous {
			return nil, ErrCorruptRecord
		}
		if index == 0 {
			identity = record.Identity
		} else if record.Identity != identity {
			return nil, ErrCorruptRecord
		}

		stateBytes, err := json.Marshal(record.Snapshot.values)
		if err != nil {
			return nil, err
		}
		stateHash := sha256.Sum256(stateBytes)
		if hex.EncodeToString(stateHash[:]) != record.Evidence.StateHash {
			return nil, ErrCorruptRecord
		}
		evidence := record.Evidence
		expectedHash := evidence.Hash
		evidence.Hash = ""
		canonical, err := json.Marshal(evidence)
		if err != nil {
			return nil, err
		}
		digest := sha256.Sum256(canonical)
		if hex.EncodeToString(digest[:]) != expectedHash {
			return nil, ErrCorruptRecord
		}
		previous = expectedHash
		for _, invariant := range entity.invariants {
			if err := invariant(record.Snapshot); err != nil {
				return nil, fmt.Errorf("%w: recovered version %d violates invariant: %v", ErrCorruptRecord, expectedVersion, err)
			}
		}
		history = append(history, record.Evidence)
	}

	last := records[len(records)-1]
	entity.identity = identity
	entity.state = clone(last.Snapshot.values)
	entity.version = last.Snapshot.Version
	entity.previousEvidence = last.Evidence.Hash
	entity.history = history
	return entity, nil
}
