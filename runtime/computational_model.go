// Computational models are versioned domain state owned by a PER Entity.
// The model package does not execute training or inference: it validates topology,
// parameter integrity, and lineage before a proposal reaches RequestTransition.
package per

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	ComputationalModelSchemaVersion uint8 = 1
	ComputationalModelCapability          = "model:write"
	computationalModelStatePrefix         = "prismatec:model:"
)

type ComputationalNodeRole string

const (
	ComputationalInput  ComputationalNodeRole = "input"
	ComputationalHidden ComputationalNodeRole = "hidden"
	ComputationalOutput ComputationalNodeRole = "output"
)

type ComputationalActivation string

const (
	ActivationIdentity ComputationalActivation = "identity"
	ActivationSigmoid  ComputationalActivation = "sigmoid"
	ActivationTanh     ComputationalActivation = "tanh"
	ActivationReLU     ComputationalActivation = "relu"
)

type ComputationalNode struct {
	ID         string                  `json:"id"`
	Role       ComputationalNodeRole   `json:"role"`
	Activation ComputationalActivation `json:"activation"`
}

type ComputationalSynapse struct {
	ID     string  `json:"id"`
	From   string  `json:"from"`
	To     string  `json:"to"`
	Weight float64 `json:"weight"`
}

// ComputationalModel is an immutable, content-digested topology revision.
// RootCID and PER entity version are supplied by the owning Entity transition;
// this object never creates a parallel identity or commit history.
type ComputationalModel struct {
	SchemaVersion  uint8                  `json:"schema_version"`
	ID             string                 `json:"id"`
	Revision       uint64                 `json:"revision"`
	PreviousDigest string                 `json:"previous_digest,omitempty"`
	Nodes          []ComputationalNode    `json:"nodes"`
	Synapses       []ComputationalSynapse `json:"synapses"`
	EvidenceCIDs   []string               `json:"evidence_cids,omitempty"`
	ContentDigest  string                 `json:"content_digest"`
}

// SealComputationalModel canonicalizes order and computes the content digest.
// It does not authenticate evidence, train parameters, or authorize persistence.
func SealComputationalModel(model ComputationalModel) (ComputationalModel, error) {
	model.ID = strings.TrimSpace(model.ID)
	model.Nodes = append([]ComputationalNode(nil), model.Nodes...)
	model.Synapses = append([]ComputationalSynapse(nil), model.Synapses...)
	model.EvidenceCIDs = sortedUniqueModelStrings(model.EvidenceCIDs)
	sort.Slice(model.Nodes, func(i, j int) bool { return model.Nodes[i].ID < model.Nodes[j].ID })
	sort.Slice(model.Synapses, func(i, j int) bool { return model.Synapses[i].ID < model.Synapses[j].ID })
	model.ContentDigest = ""
	if err := validateComputationalModel(model, false); err != nil {
		return ComputationalModel{}, err
	}
	digest, err := computationalModelDigest(model)
	if err != nil {
		return ComputationalModel{}, err
	}
	model.ContentDigest = digest
	return model, nil
}

func (model ComputationalModel) Validate() error {
	if err := validateComputationalModel(model, true); err != nil {
		return err
	}
	digest, err := computationalModelDigest(model)
	if err != nil {
		return err
	}
	if model.ContentDigest != digest {
		return fmt.Errorf("per: computational model content digest mismatch")
	}
	return nil
}

func validateComputationalModel(model ComputationalModel, requireDigest bool) error {
	if model.SchemaVersion != ComputationalModelSchemaVersion ||
		strings.TrimSpace(model.ID) == "" || model.Revision == 0 {
		return fmt.Errorf("per: invalid computational model schema, ID, or revision")
	}
	if model.Revision == 1 && model.PreviousDigest != "" {
		return fmt.Errorf("per: initial computational model cannot have a previous digest")
	}
	if model.Revision > 1 && !validSHA256Digest(model.PreviousDigest) {
		return fmt.Errorf("per: non-initial computational model requires a previous digest")
	}
	if requireDigest && !validSHA256Digest(model.ContentDigest) {
		return fmt.Errorf("per: computational model requires a SHA-256 content digest")
	}
	if len(model.Nodes) == 0 {
		return fmt.Errorf("per: computational model requires at least one node")
	}
	nodes := make(map[string]ComputationalNode, len(model.Nodes))
	for _, node := range model.Nodes {
		if strings.TrimSpace(node.ID) == "" {
			return fmt.Errorf("per: computational node requires an ID")
		}
		if _, exists := nodes[node.ID]; exists {
			return fmt.Errorf("per: duplicate computational node %q", node.ID)
		}
		switch node.Role {
		case ComputationalInput, ComputationalHidden, ComputationalOutput:
		default:
			return fmt.Errorf("per: computational node %q has an invalid role", node.ID)
		}
		switch node.Activation {
		case ActivationIdentity, ActivationSigmoid, ActivationTanh, ActivationReLU:
		default:
			return fmt.Errorf("per: computational node %q has an invalid activation", node.ID)
		}
		nodes[node.ID] = node
	}
	synapseIDs := make(map[string]struct{}, len(model.Synapses))
	edges := make(map[string]struct{}, len(model.Synapses))
	for _, synapse := range model.Synapses {
		if strings.TrimSpace(synapse.ID) == "" {
			return fmt.Errorf("per: computational synapse requires an ID")
		}
		if _, exists := synapseIDs[synapse.ID]; exists {
			return fmt.Errorf("per: duplicate computational synapse %q", synapse.ID)
		}
		synapseIDs[synapse.ID] = struct{}{}
		source, sourceOK := nodes[synapse.From]
		target, targetOK := nodes[synapse.To]
		if !sourceOK || !targetOK {
			return fmt.Errorf("per: computational synapse %q has an unknown endpoint", synapse.ID)
		}
		if synapse.From == synapse.To || source.Role == ComputationalOutput || target.Role == ComputationalInput {
			return fmt.Errorf("per: computational synapse %q has an invalid direction", synapse.ID)
		}
		if math.IsNaN(synapse.Weight) || math.IsInf(synapse.Weight, 0) || synapse.Weight < 0 || synapse.Weight > 1 {
			return fmt.Errorf("per: computational synapse %q weight must be finite and within [0,1]", synapse.ID)
		}
		edge := synapse.From + "\x00" + synapse.To
		if _, exists := edges[edge]; exists {
			return fmt.Errorf("per: duplicate computational edge %q -> %q", synapse.From, synapse.To)
		}
		edges[edge] = struct{}{}
	}
	if len(sortedUniqueModelStrings(model.EvidenceCIDs)) != len(model.EvidenceCIDs) {
		return fmt.Errorf("per: computational model evidence references must be unique")
	}
	for _, cid := range model.EvidenceCIDs {
		if strings.TrimSpace(cid) == "" {
			return fmt.Errorf("per: computational model evidence reference cannot be empty")
		}
	}
	return nil
}

func computationalModelDigest(model ComputationalModel) (string, error) {
	model.ContentDigest = ""
	encoded, err := json.Marshal(model)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func validSHA256Digest(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func computationalModelStateKey(id string) string {
	return computationalModelStatePrefix + id
}

// ComputationalModelProposal is a typed Gene operation. It can only modify the
// isolated MutableState draft; RequestTransition remains the sole commit path.
type ComputationalModelProposal struct {
	model ComputationalModel
}

func NewComputationalModelProposal(model ComputationalModel) (ComputationalModelProposal, error) {
	if err := model.Validate(); err != nil {
		return ComputationalModelProposal{}, err
	}
	return ComputationalModelProposal{model: model}, nil
}

func (proposal ComputationalModelProposal) Apply(state *MutableState) error {
	if state == nil {
		return fmt.Errorf("per: computational model proposal requires a transition draft")
	}
	model := proposal.model
	if err := model.Validate(); err != nil {
		return err
	}
	key := computationalModelStateKey(model.ID)
	previousJSON, exists := state.Value(key)
	if !exists {
		if model.Revision != 1 || model.PreviousDigest != "" {
			return fmt.Errorf("per: first computational model revision must be 1")
		}
	} else {
		var previous ComputationalModel
		if err := json.Unmarshal([]byte(previousJSON), &previous); err != nil {
			return fmt.Errorf("per: stored computational model is invalid: %w", err)
		}
		if err := previous.Validate(); err != nil {
			return fmt.Errorf("per: stored computational model failed validation: %w", err)
		}
		if previous.ID != model.ID || previous.Revision == ^uint64(0) ||
			model.Revision != previous.Revision+1 || model.PreviousDigest != previous.ContentDigest {
			return fmt.Errorf("per: computational model revision or lineage is stale")
		}
	}
	encoded, err := json.Marshal(model)
	if err != nil {
		return err
	}
	state.Set(key, string(encoded))
	return nil
}

// LoadComputationalModel reads a validated model from an immutable entity snapshot.
func LoadComputationalModel(snapshot Snapshot, id string) (ComputationalModel, bool, error) {
	encoded, exists := snapshot.Value(computationalModelStateKey(strings.TrimSpace(id)))
	if !exists {
		return ComputationalModel{}, false, nil
	}
	var model ComputationalModel
	if err := json.Unmarshal([]byte(encoded), &model); err != nil {
		return ComputationalModel{}, true, fmt.Errorf("per: decode computational model: %w", err)
	}
	if err := model.Validate(); err != nil {
		return ComputationalModel{}, true, err
	}
	return model, true, nil
}

func sortedUniqueModelStrings(values []string) []string {
	unique := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if _, exists := unique[value]; exists {
			continue
		}
		unique[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}


// ListComputationalModels returns every validated computational model in a
// committed snapshot, ordered by stable model ID. Corrupt model state fails
// closed instead of being silently omitted from an ARKEA projection.
func ListComputationalModels(snapshot Snapshot) ([]ComputationalModel, error) {
	models := make([]ComputationalModel, 0)
	for _, key := range snapshot.SortedKeys() {
		if !strings.HasPrefix(key, computationalModelStatePrefix) {
			continue
		}
		id := strings.TrimPrefix(key, computationalModelStatePrefix)
		if id == "" {
			return nil, fmt.Errorf("per: computational model state key has an empty ID")
		}
		encoded, exists := snapshot.Value(key)
		if !exists {
			return nil, fmt.Errorf("per: computational model state changed during snapshot inspection")
		}
		var model ComputationalModel
		if err := json.Unmarshal([]byte(encoded), &model); err != nil {
			return nil, fmt.Errorf("per: decode computational model %q: %w", id, err)
		}
		if model.ID != id {
			return nil, fmt.Errorf("per: computational model state key/ID mismatch for %q", id)
		}
		if err := model.Validate(); err != nil {
			return nil, fmt.Errorf("per: computational model %q failed validation: %w", id, err)
		}
		models = append(models, model)
	}
	return models, nil
}
