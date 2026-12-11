package per

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"strings"
	"encoding/base64"

	"github.com/libp2p/go-libp2p/core/peer"
)

// RollbackWitness is a separately administered monotonic checkpoint authority.
// Production deployments should use at least two witnesses in independent
// provider/account and backup failure domains.
type RollbackWitness interface {
	Validate() error
	WitnessID() string
	WitnessFailureDomain() string
	WitnessPublicKey() ed25519.PublicKey
	WitnessConfigID() string
	PublishCheckpoint(context.Context, RootCID, peer.ID, CustodyLedgerHead, ed25519.PrivateKey) error
	ReadCheckpoint(context.Context, RootCID, peer.ID) (RollbackWitnessCheckpoint, error)
}

// QuorumRollbackWitness requires every configured witness to acknowledge writes
// and report the same high-water tuple. Partial writes are safe to retry because
// checkpoint publication is idempotent. Any unavailable or divergent witness
// fails closed; a single rolled-back witness cannot authorize an older ledger.
type QuorumRollbackWitness struct {
	Witnesses []RollbackWitness
}

func (q *QuorumRollbackWitness) Validate() error {
	if q == nil || len(q.Witnesses) < 2 {
		return fmt.Errorf("%w: at least two independent rollback witnesses are required", ErrInvalidConfig)
	}
	ids := make(map[string]struct{}, len(q.Witnesses))
	keys := make(map[string]struct{}, len(q.Witnesses))
	domains := make(map[string]struct{}, len(q.Witnesses))
	for _, witness := range q.Witnesses {
		if witness == nil {
			return ErrInvalidConfig
		}
		if err := witness.Validate(); err != nil {
			return err
		}
		id := witness.WitnessID()
		key := string(witness.WitnessPublicKey())
		domain := witness.WitnessFailureDomain()
		if id == "" || key == "" || domain == "" {
			return ErrInvalidConfig
		}
		if _, exists := ids[id]; exists {
			return fmt.Errorf("%w: duplicate rollback witness service identity", ErrInvalidConfig)
		}
		if _, exists := keys[key]; exists {
			return fmt.Errorf("%w: duplicate rollback witness signing key", ErrInvalidConfig)
		}
		if _, exists := domains[domain]; exists {
			return fmt.Errorf("%w: rollback witnesses share a failure domain", ErrInvalidConfig)
		}
		ids[id] = struct{}{}
		keys[key] = struct{}{}
		domains[domain] = struct{}{}
	}
	return nil
}

func (q *QuorumRollbackWitness) WitnessID() string {
	if q == nil {
		return ""
	}
	return "quorum"
}

func (q *QuorumRollbackWitness) WitnessPublicKey() ed25519.PublicKey {
	return nil // A quorum has no single signing key; each member is pinned separately.
}
func (q *QuorumRollbackWitness) WitnessConfigID() string {
	if q == nil {
		return ""
	}
	parts := make([]string, 0, len(q.Witnesses))
	for _, witness := range q.Witnesses {
		if witness == nil {
			return ""
		}
		parts = append(parts, witness.WitnessConfigID())
	}
	return "quorum:" + strings.Join(parts, "|")
}


func (q *QuorumRollbackWitness) PublishCheckpoint(ctx context.Context, root RootCID, authority peer.ID, head CustodyLedgerHead, authorityKey ed25519.PrivateKey) error {
	if err := q.Validate(); err != nil {
		return err
	}
	var failures []error
	for _, witness := range q.Witnesses {
		if err := witness.PublishCheckpoint(ctx, root, authority, head, authorityKey); err != nil {
			failures = append(failures, fmt.Errorf("witness %s: %w", witness.WitnessID(), err))
		}
	}
	if len(failures) != 0 {
		return fmt.Errorf("%w: %v", ErrRollbackWitnessRejected, failures)
	}
	return nil
}

func (q *QuorumRollbackWitness) ReadCheckpoint(ctx context.Context, root RootCID, authority peer.ID) (RollbackWitnessCheckpoint, error) {
	if err := q.Validate(); err != nil {
		return RollbackWitnessCheckpoint{}, err
	}
	var expected *RollbackWitnessCheckpoint
	for _, witness := range q.Witnesses {
		checkpoint, err := witness.ReadCheckpoint(ctx, root, authority)
		if err != nil {
			return RollbackWitnessCheckpoint{}, fmt.Errorf("%w: witness %s read failed: %v", ErrRollbackWitnessRejected, witness.WitnessID(), err)
		}
		if expected == nil {
			copy := checkpoint
			expected = &copy
			continue
		}
		if checkpoint != *expected {
			return RollbackWitnessCheckpoint{}, fmt.Errorf("%w: independent witness checkpoints diverge", ErrRollbackWitnessRejected)
		}
	}
	if expected == nil {
		return RollbackWitnessCheckpoint{}, ErrInvalidConfig
	}
	return *expected, nil
}
