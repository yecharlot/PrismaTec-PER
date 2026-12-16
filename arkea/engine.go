package arkea

import (
	"fmt"
	"sort"
	"strings"
)

// IntellectualNature identifies the kind of relation an engine is designed
// to operate on. It is semantic metadata, not a claim of generality.
type IntellectualNature string

const (
	NatureRelationalInference IntellectualNature = "relational-inference"
	NatureStructuralAnalysis  IntellectualNature = "structural-analysis"
	NatureAbstractionCreation IntellectualNature = "abstraction-creation"
)

// EngineDescriptor is the implementation-independent contract exposed by an
// intellectual engine. It describes conditions and limits, not source code.
type EngineDescriptor struct {
	ID                 string             `json:"id"`
	Version            uint64             `json:"version"`
	Nature             IntellectualNature `json:"nature"`
	Capabilities       []string           `json:"capabilities"`
	RequiredInputs     []string           `json:"required_inputs"`
	Produces           []string           `json:"produces"`
	Constraints        []string           `json:"constraints"`
	EvidenceCIDs       []string           `json:"evidence_cids"`
	SourceCapabilities []string           `json:"source_capabilities,omitempty"`
}

// EngineNeed declares what kind of intellectual operation an abstraction needs.
type EngineNeed struct {
	Nature               IntellectualNature `json:"nature"`
	RequiredCapabilities []string           `json:"required_capabilities"`
	AvailableInputs      []string           `json:"available_inputs"`
	RequiredOutputs      []string           `json:"required_outputs"`
}

// EngineSelection is a deterministic compatibility assessment. It does not
// instantiate code, grant authority, or claim that a suitable engine exists.
type EngineSelection struct {
	Selected EngineDescriptor  `json:"selected"`
	Eligible bool              `json:"eligible"`
	Rejected []EngineRejection `json:"rejected,omitempty"`
	Reason   string            `json:"reason"`
}

type EngineRejection struct {
	EngineID string   `json:"engine_id"`
	Missing  []string `json:"missing"`
}

// SelectIntellectualEngine selects only engines whose declared contract
// satisfies the need. Exact nature matching is intentional: no semantic
// guessing or similarity score can silently substitute one kind of reasoning.
func SelectIntellectualEngine(need EngineNeed, engines []EngineDescriptor) (EngineSelection, error) {
	if need.Nature == "" {
		return EngineSelection{}, fmt.Errorf("arkea: intellectual nature is required")
	}
	if err := uniqueIDs("required capability", need.RequiredCapabilities); err != nil {
		return EngineSelection{}, err
	}
	if err := uniqueIDs("available input", need.AvailableInputs); err != nil {
		return EngineSelection{}, err
	}
	if err := uniqueIDs("required output", need.RequiredOutputs); err != nil {
		return EngineSelection{}, err
	}
	ordered := append([]EngineDescriptor(nil), engines...)
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].ID != ordered[j].ID {
			return ordered[i].ID < ordered[j].ID
		}
		return ordered[i].Version < ordered[j].Version
	})
	selection := EngineSelection{Reason: "No registered engine satisfies the complete declared contract."}
	for i, engine := range ordered {
		if strings.TrimSpace(engine.ID) == "" || engine.Version == 0 || engine.Nature == "" {
			return EngineSelection{}, fmt.Errorf("arkea: engine %d has incomplete identity or nature", i)
		}
		if i > 0 && engine.ID == ordered[i-1].ID && engine.Version == ordered[i-1].Version {
			return EngineSelection{}, fmt.Errorf("arkea: duplicate engine descriptor %q version %d", engine.ID, engine.Version)
		}
		if err := uniqueIDs("engine capability", engine.Capabilities); err != nil {
			return EngineSelection{}, err
		}
		if err := uniqueIDs("engine input", engine.RequiredInputs); err != nil {
			return EngineSelection{}, err
		}
		if err := uniqueIDs("engine output", engine.Produces); err != nil {
			return EngineSelection{}, err
		}
		if len(engine.EvidenceCIDs) == 0 {
			return EngineSelection{}, fmt.Errorf("arkea: engine %q lacks evidence references", engine.ID)
		}
		missing := make([]string, 0)
		if engine.Nature != need.Nature {
			missing = append(missing, "nature:"+string(need.Nature))
		}
		for _, id := range need.RequiredCapabilities {
			if !has(engine.Capabilities, id) {
				missing = append(missing, "capability:"+id)
			}
		}
		for _, id := range engine.RequiredInputs {
			if !has(need.AvailableInputs, id) {
				missing = append(missing, "input:"+id)
			}
		}
		for _, id := range need.RequiredOutputs {
			if !has(engine.Produces, id) {
				missing = append(missing, "output:"+id)
			}
		}
		if len(missing) == 0 {
			if !selection.Eligible || engine.Version > selection.Selected.Version || (engine.Version == selection.Selected.Version && engine.ID < selection.Selected.ID) {
				selection.Selected = engine
				selection.Eligible = true
			}
		} else {
			selection.Rejected = append(selection.Rejected, EngineRejection{EngineID: engine.ID, Missing: missing})
		}
	}
	if selection.Eligible {
		selection.Reason = "The selected engine satisfies the exact declared nature, inputs, outputs, and capabilities."
	}
	return selection, nil
}

func has(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
