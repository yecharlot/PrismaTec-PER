// ES: Creencias epistemológicas de PrismaTec-Core representadas como objetos
// tipados y verificables dentro de PER. La evidencia se referencia por CID; este
// modelo no convierte procedencia declarada en autenticidad ni concede autoridad.
// EN: Typed PrismaTec-Core epistemic beliefs represented as verifiable objects in
// PER. Evidence is referenced by CID; declared provenance is not authentication and
// this model grants no authority.
package per

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	cid "github.com/ipfs/go-cid"
)

// CoreBeliefProfile identifies the semantics used by a belief value.
type CoreBeliefProfile string

const (
	CoreBeliefSchemaVersion uint8             = 1
	CoreBeliefPrismaTecV1   CoreBeliefProfile = "prismatec-core/epistemic/v1"
)

// CoreEvidenceRef points to immutable evidence content and records its declared origin.
// Source fields are provenance claims; authentication/authorization is a separate layer.
type CoreEvidenceRef struct {
	CID        string    `json:"cid"`
	SourceKind string    `json:"source_kind"`
	SourceID   string    `json:"source_id"`
	ObservedAt time.Time `json:"observed_at"`
}

// CoreBelief is an immutable epistemic assertion scoped to one persistent organism.
// Core's 0/1/2 profile is preserved here and is never interpreted as PER Zyrion directly.
type CoreBelief struct {
	SchemaVersion uint8              `json:"schema_version"`
	RootCID       RootCID            `json:"root_cid"`
	Profile       CoreBeliefProfile  `json:"profile"`
	Subject       string             `json:"subject"`
	Relation      string             `json:"relation"`
	Object        string             `json:"object"`
	Value         CoreEpistemicValue `json:"value"`
	Evidence      []CoreEvidenceRef  `json:"evidence"`
	ObservedAt    time.Time          `json:"observed_at"`
}

// NewCoreBelief validates and normalizes a belief, including a defensive evidence copy.
func NewCoreBelief(root RootCID, subject, relation, object string, value CoreEpistemicValue, evidence []CoreEvidenceRef, observedAt time.Time) (CoreBelief, error) {
	belief := CoreBelief{
		SchemaVersion: CoreBeliefSchemaVersion,
		RootCID:       root,
		Profile:       CoreBeliefPrismaTecV1,
		Subject:       strings.TrimSpace(subject),
		Relation:      strings.TrimSpace(relation),
		Object:        strings.TrimSpace(object),
		Value:         value,
		Evidence:      append([]CoreEvidenceRef(nil), evidence...),
		ObservedAt:    observedAt.UTC(),
	}
	for index := range belief.Evidence {
		decoded, err := cid.Decode(belief.Evidence[index].CID)
		if err == nil {
			belief.Evidence[index].CID = decoded.String()
		}
		belief.Evidence[index].SourceKind = strings.TrimSpace(belief.Evidence[index].SourceKind)
		belief.Evidence[index].SourceID = strings.TrimSpace(belief.Evidence[index].SourceID)
		belief.Evidence[index].ObservedAt = belief.Evidence[index].ObservedAt.UTC()
	}
	sort.Slice(belief.Evidence, func(i, j int) bool {
		left, right := belief.Evidence[i], belief.Evidence[j]
		if left.CID != right.CID {
			return left.CID < right.CID
		}
		if left.SourceKind != right.SourceKind {
			return left.SourceKind < right.SourceKind
		}
		if left.SourceID != right.SourceID {
			return left.SourceID < right.SourceID
		}
		return left.ObservedAt.Before(right.ObservedAt)
	})
	if err := belief.Validate(); err != nil {
		return CoreBelief{}, err
	}
	return belief, nil
}

// Validate enforces the Core belief profile and CIDv1/raw evidence references.
func (belief CoreBelief) Validate() error {
	if belief.SchemaVersion != CoreBeliefSchemaVersion ||
		belief.RootCID == "" ||
		belief.Profile != CoreBeliefPrismaTecV1 ||
		strings.TrimSpace(belief.Subject) == "" ||
		strings.TrimSpace(belief.Relation) == "" ||
		strings.TrimSpace(belief.Object) == "" ||
		!belief.Value.Valid() ||
		belief.ObservedAt.IsZero() ||
		len(belief.Evidence) == 0 {
		return fmt.Errorf("%w: invalid PrismaTec-Core belief", ErrCorruptRecord)
	}
	seen := make(map[string]struct{}, len(belief.Evidence))
	for _, reference := range belief.Evidence {
		decoded, err := cid.Decode(reference.CID)
		if err != nil || decoded.Version() != 1 || decoded.Type() != cid.Raw ||
			strings.TrimSpace(reference.SourceKind) == "" ||
			strings.TrimSpace(reference.SourceID) == "" ||
			reference.ObservedAt.IsZero() {
			return fmt.Errorf("%w: invalid belief evidence reference", ErrCorruptRecord)
		}
		key := decoded.String() + "\x00" + reference.SourceKind + "\x00" + reference.SourceID + "\x00" + reference.ObservedAt.UTC().Format(time.RFC3339Nano)
		if _, exists := seen[key]; exists {
			return fmt.Errorf("%w: duplicate belief evidence reference", ErrCorruptRecord)
		}
		seen[key] = struct{}{}
	}
	return nil
}

// Clone returns an independent copy of the belief and its evidence references.
func (belief CoreBelief) Clone() CoreBelief {
	belief.Evidence = append([]CoreEvidenceRef(nil), belief.Evidence...)
	return belief
}

// ToZyrion adapts only the epistemic value. Evidence and authority are unchanged.
func (belief CoreBelief) ToZyrion() (ZyrionValue, error) {
	if err := belief.Validate(); err != nil {
		return ZyrionIndeterminate, err
	}
	return AdaptCoreEpistemicValue(belief.Value)
}

// CanonicalBytes serializes the normalized belief deterministically.
func (belief CoreBelief) CanonicalBytes() ([]byte, error) {
	if err := belief.Validate(); err != nil {
		return nil, err
	}
	normalized := belief.Clone()
	normalized.ObservedAt = normalized.ObservedAt.UTC()
	for index := range normalized.Evidence {
		decoded, err := cid.Decode(normalized.Evidence[index].CID)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid belief evidence CID", ErrCorruptRecord)
		}
		normalized.Evidence[index].CID = decoded.String()
		normalized.Evidence[index].ObservedAt = normalized.Evidence[index].ObservedAt.UTC()
	}
	sort.Slice(normalized.Evidence, func(i, j int) bool {
		left, right := normalized.Evidence[i], normalized.Evidence[j]
		if left.CID != right.CID {
			return left.CID < right.CID
		}
		if left.SourceKind != right.SourceKind {
			return left.SourceKind < right.SourceKind
		}
		if left.SourceID != right.SourceID {
			return left.SourceID < right.SourceID
		}
		return left.ObservedAt.Before(right.ObservedAt)
	})
	return json.Marshal(normalized)
}

// ContentCID returns the immutable address of this canonical belief payload.
// It does not persist or pin the block; callers must include it in an accepted commit.
func (belief CoreBelief) ContentCID() (string, error) {
	payload, err := belief.CanonicalBytes()
	if err != nil {
		return "", err
	}
	return ContentCID(payload)
}

// VerifyCoreBeliefEvidence verifies that every referenced evidence block exists locally
// and matches its CID. It does not authenticate the source's declared identity.
func (store *IPFSStore) VerifyCoreBeliefEvidence(ctx context.Context, belief CoreBelief) error {
	if store == nil || ctx == nil {
		return ErrInvalidConfig
	}
	if err := belief.Validate(); err != nil {
		return err
	}
	for _, reference := range belief.Evidence {
		if err := ctx.Err(); err != nil {
			return err
		}
		decoded, err := cid.Decode(reference.CID)
		if err != nil {
			return fmt.Errorf("%w: invalid belief evidence CID", ErrCorruptRecord)
		}
		canonicalCID := decoded.String()
		payload, err := store.GetBlock(ctx, canonicalCID)
		if err != nil {
			return fmt.Errorf("per: verify belief evidence %s: %w", reference.CID, err)
		}
		actual, err := ContentCID(payload)
		if err != nil || actual != canonicalCID {
			return fmt.Errorf("%w: belief evidence CID mismatch", ErrCorruptRecord)
		}
	}
	return nil
}

// EqualCoreBeliefPayload compares canonical encodings, not pointer or slice identity.
func EqualCoreBeliefPayload(left, right CoreBelief) bool {
	leftBytes, leftErr := left.CanonicalBytes()
	rightBytes, rightErr := right.CanonicalBytes()
	return leftErr == nil && rightErr == nil && bytes.Equal(leftBytes, rightBytes)
}


// VerifyCoreBeliefsEvidence verifies every evidence block referenced by a belief set.
func (store *IPFSStore) VerifyCoreBeliefsEvidence(ctx context.Context, beliefs []CoreBelief) error {
	if len(beliefs) == 0 {
		return fmt.Errorf("%w: empty Core belief set", ErrCorruptRecord)
	}
	for index, belief := range beliefs {
		if err := store.VerifyCoreBeliefEvidence(ctx, belief); err != nil {
			return fmt.Errorf("per: verify Core belief %d: %w", index, err)
		}
	}
	return nil
}
