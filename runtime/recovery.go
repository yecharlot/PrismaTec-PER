package per

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// RecordLoader loads an entity's complete ordered history from content-addressed storage.
type RecordLoader interface {
	LoadRecords(context.Context, RootCID) ([]Record, error)
}

// verifyRecord checks the immutable state and evidence hashes before a record is accepted.
func verifyRecord(record Record) error {
	if record.Identity.RootCID == "" || record.Evidence.RootCID != record.Identity.RootCID ||
		record.Snapshot.Version == 0 || record.Evidence.ToVersion != record.Snapshot.Version ||
		record.Evidence.FromVersion == ^uint64(0) ||
		record.Evidence.FromVersion+1 != record.Evidence.ToVersion {
		return ErrCorruptRecord
	}
	if record.Cognition != nil {
		if err := record.Cognition.Validate(); err != nil ||
			record.Cognition.RootCID != record.Identity.RootCID ||
			record.Cognition.TransitionID != record.Evidence.TransitionID ||
			record.Cognition.ObservedVersion != record.Evidence.FromVersion {
			return ErrCorruptRecord
		}
	}
	if record.AOSDefinition != nil {
		definitionCID, err := record.AOSDefinition.BlockCID()
		if err != nil || record.AOSDefinition.RootCID != record.Identity.RootCID ||
			record.AOSDefinition.EffectiveEntityVersion != record.Snapshot.Version ||
			record.AOSDefinitionCID != definitionCID {
			return ErrCorruptRecord
		}
	}
	stateBytes, err := json.Marshal(record.Snapshot.Data())
	if err != nil {
		return err
	}
	stateHash := sha256.Sum256(stateBytes)
	if hex.EncodeToString(stateHash[:]) != record.Evidence.StateHash {
		return ErrCorruptRecord
	}
	evidence := record.Evidence
	expectedHash := evidence.Hash
	evidence.Hash = ""
	canonical, err := json.Marshal(evidence)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(canonical)
	if hex.EncodeToString(digest[:]) != expectedHash {
		return ErrCorruptRecord
	}
	return nil
}

// RecoverEntity reconstructs memory, version and causal history from verified CID blocks.
// RootCID is stable; NodeID and PeerID are restored from the latest committed record.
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
		if config.RequireSignedTransitions && config.RootAuthorityAnchor != nil {
			return nil, ErrCorruptRecord
		}
		return entity, nil
	}

	history := make([]Evidence, 0, len(records))
	cognitiveHistory := make([]CognitiveRecord, 0)
	var previous string
	previousState := clone(config.Initial)
	var identity Identity
	for index, record := range records {
		version := uint64(index + 1)
		if record.Identity.RootCID != config.Identity.RootCID ||
			record.Snapshot.Version != version ||
			record.Evidence.FromVersion != version-1 ||
			record.Evidence.PreviousHash != previous {
			return nil, ErrCorruptRecord
		}
		if err := verifyRecord(record); err != nil {
			return nil, err
		}
		if !config.RequireSignedTransitions {
			if _, alreadyBootstrapped := previousState[RootAuthorityStateKey]; alreadyBootstrapped {
				return nil, ErrCorruptRecord
			}
			if _, bootstrapped := record.Snapshot.values[RootAuthorityStateKey]; bootstrapped {
				return nil, ErrStrictAuthorityRequired
			}
			if record.Authorization != nil || record.Evidence.AuthorizationDigest != "" {
				return nil, ErrStrictAuthorityRequired
			}
		}
		if config.RequireSignedTransitions && record.Authorization != nil {
			verifier, ok := config.Authenticator.(TransitionProofAuthenticator)
			if !ok || verifier.VerifyTransitionAuthorization(ctx, record) != nil {
				return nil, ErrCorruptRecord
			}
		}
		if config.RequireSignedTransitions && record.Authorization == nil && record.Evidence.AuthorizationDigest != "" {
			return nil, ErrCorruptRecord
		}
		if config.RequireSignedTransitions {
			if err := verifyRootAuthorityRecord(config.Identity.RootCID, version, previousState, record, config.Authenticator); err != nil {
				return nil, fmt.Errorf("%w: root authority history at version %d: %v", ErrCorruptRecord, version, err)
			}
		}
		// Custody and transport identities may legitimately change while RootCID remains stable.
		identity = record.Identity
		previous = record.Evidence.Hash
		previousState = record.Snapshot.Data()
		for _, invariant := range entity.invariants {
			if err := invariant(record.Snapshot); err != nil {
				return nil, fmt.Errorf("%w: recovered version %d violates invariant: %v", ErrCorruptRecord, version, err)
			}
		}
		history = append(history, record.Evidence)
		if record.Cognition != nil {
			cognitiveHistory = append(cognitiveHistory, *cloneCognitiveRecord(record.Cognition))
		}
	}

	if config.RequireSignedTransitions {
		_, hasAuthority := records[len(records)-1].Snapshot.values[RootAuthorityStateKey]
		if config.RootAuthorityAnchor != nil {
			if !hasAuthority || verifyRootAuthorityAnchor(records, *config.RootAuthorityAnchor) != nil {
				return nil, ErrCorruptRecord
			}
		} else if hasAuthority {
			return nil, ErrInvalidConfig
		} else if !config.AllowRootAuthorityBootstrapMigration {
			return nil, ErrInvalidConfig
		}
	}
	last := records[len(records)-1]
	entity.identity = identity
	entity.state = last.Snapshot.Data()
	entity.version = last.Snapshot.Version
	entity.previousEvidence = last.Evidence.Hash
	entity.history = history
	entity.cognitiveHistory = cognitiveHistory
	entity.aosDefinitionCID = last.AOSDefinitionCID
	return entity, nil
}
