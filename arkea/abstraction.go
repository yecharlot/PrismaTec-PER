// Package arkea defines the first native contracts for recursive abstract
// intelligence. Persistent identity and committed state remain owned by PER.
package arkea

import (
	"fmt"
	"strings"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const AbstractionSchemaVersion uint8 = 1

// Provenance records an explicit origin relationship. It does not imply that
// the parent controls the child or owns its future evolution.
type Provenance struct {
	ParentRootCID per.RootCID `json:"parent_root_cid"`
	ParentVersion uint64      `json:"parent_version"`
	Relation      string      `json:"relation"`
	EvidenceCID   string      `json:"evidence_cid,omitempty"`
}

// Relation is a semantic relationship, not an executable reference.
type Relation struct {
	ID        string `json:"id"`
	Predicate string `json:"predicate"`
	Target    string `json:"target"`
}

// Capability describes what an abstraction can do. It is not a PER capability
// and never grants authority to perform a transition.
type Capability struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Contract    string `json:"contract"`
}

// Constraint states a declared condition or limit on an abstraction.
type Constraint struct {
	ID        string `json:"id"`
	Statement string `json:"statement"`
}

// AbstractionSpec contains the semantic description supplied by its creator.
type AbstractionSpec struct {
	Label        string       `json:"label"`
	Relations    []Relation   `json:"relations"`
	Capabilities []Capability `json:"capabilities"`
	Constraints  []Constraint `json:"constraints"`
	Provenance   []Provenance `json:"provenance"`
}

// Abstraction is a version-scoped semantic descriptor bound to one PER entity.
// It deliberately does not duplicate the entity's committed memory or identity.
type Abstraction struct {
	SchemaVersion uint8        `json:"schema_version"`
	RootCID       per.RootCID  `json:"root_cid"`
	EntityVersion uint64       `json:"entity_version"`
	Label         string       `json:"label"`
	Relations     []Relation   `json:"relations,omitempty"`
	Capabilities  []Capability `json:"capabilities,omitempty"`
	Constraints   []Constraint `json:"constraints,omitempty"`
	Provenance    []Provenance `json:"provenance,omitempty"`
}

// NewAbstraction binds a semantic descriptor to the current identity and
// snapshot version of a PER entity. The entity remains the source of truth.
func NewAbstraction(entity *per.Entity, spec AbstractionSpec) (Abstraction, error) {
	if entity == nil {
		return Abstraction{}, fmt.Errorf("arkea: PER entity is required")
	}
	identity := entity.Identity()
	snapshot := entity.Snapshot()
	abstraction := Abstraction{
		SchemaVersion: AbstractionSchemaVersion,
		RootCID:       identity.RootCID,
		EntityVersion: snapshot.Version,
		Label:         strings.TrimSpace(spec.Label),
		Relations:     append([]Relation(nil), spec.Relations...),
		Capabilities:  append([]Capability(nil), spec.Capabilities...),
		Constraints:   append([]Constraint(nil), spec.Constraints...),
		Provenance:    append([]Provenance(nil), spec.Provenance...),
	}
	if err := abstraction.Validate(); err != nil {
		return Abstraction{}, err
	}
	if err := abstraction.ValidateBinding(entity); err != nil {
		return Abstraction{}, err
	}
	return abstraction, nil
}

// Validate checks the semantic descriptor and its declared provenance.
func (a Abstraction) Validate() error {
	if a.SchemaVersion != AbstractionSchemaVersion || a.RootCID == "" || strings.TrimSpace(a.Label) == "" {
		return fmt.Errorf("arkea: invalid abstraction identity or label")
	}
	if err := uniqueIDs("relation", relationIDs(a.Relations)); err != nil {
		return err
	}
	for _, relation := range a.Relations {
		if strings.TrimSpace(relation.Predicate) == "" || strings.TrimSpace(relation.Target) == "" {
			return fmt.Errorf("arkea: relation requires predicate and target")
		}
	}
	if err := uniqueIDs("capability", capabilityIDs(a.Capabilities)); err != nil {
		return err
	}
	for _, capability := range a.Capabilities {
		if strings.TrimSpace(capability.Description) == "" || strings.TrimSpace(capability.Contract) == "" {
			return fmt.Errorf("arkea: capability requires description and contract")
		}
	}
	if err := uniqueIDs("constraint", constraintIDs(a.Constraints)); err != nil {
		return err
	}
	for _, constraint := range a.Constraints {
		if strings.TrimSpace(constraint.Statement) == "" {
			return fmt.Errorf("arkea: constraint statement is required")
		}
	}
	for _, origin := range a.Provenance {
		if origin.ParentRootCID == "" || origin.ParentRootCID == a.RootCID || strings.TrimSpace(origin.Relation) == "" {
			return fmt.Errorf("arkea: invalid or self-referential provenance")
		}
	}
	return nil
}

// ValidateBinding detects stale descriptors and identity substitution.
func (a Abstraction) ValidateBinding(entity *per.Entity) error {
	if entity == nil {
		return fmt.Errorf("arkea: PER entity is required")
	}
	if err := a.Validate(); err != nil {
		return err
	}
	if entity.Identity().RootCID != a.RootCID {
		return fmt.Errorf("arkea: abstraction RootCID does not match PER entity")
	}
	if entity.Snapshot().Version != a.EntityVersion {
		return fmt.Errorf("arkea: abstraction is bound to a different PER entity version")
	}
	return nil
}

func relationIDs(items []Relation) []string {
	ids := make([]string, len(items))
	for i := range items {
		ids[i] = items[i].ID
	}
	return ids
}

func capabilityIDs(items []Capability) []string {
	ids := make([]string, len(items))
	for i := range items {
		ids[i] = items[i].ID
	}
	return ids
}

func constraintIDs(items []Constraint) []string {
	ids := make([]string, len(items))
	for i := range items {
		ids[i] = items[i].ID
	}
	return ids
}

func uniqueIDs(kind string, ids []string) error {
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			return fmt.Errorf("arkea: %s ID is required", kind)
		}
		if _, exists := seen[id]; exists {
			return fmt.Errorf("arkea: duplicate %s ID %q", kind, id)
		}
		seen[id] = struct{}{}
	}
	return nil
}
