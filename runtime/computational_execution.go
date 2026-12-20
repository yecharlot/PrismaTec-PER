// Computational execution state is a versioned PER snapshot, separate from
// the immutable topology definition in ComputationalModel. This file defines
// the recoverable state contract; it does not execute neurons or learn weights.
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
	ComputationalExecutionSchemaVersion uint8 = 1
	ComputationalExecutionCapability          = "model:execute"
	computationalExecutionStatePrefix         = "prismatec:execution:"
	maxPendingComputationalPulses             = 4096
	maxPendingComputationalCauses             = 4096
	maxComputationalPulseTTL                  = 1024
)

type ComputationalExecutionStatus string

const (
	ExecutionRunning   ComputationalExecutionStatus = "running"
	ExecutionPaused    ComputationalExecutionStatus = "paused"
	ExecutionCompleted ComputationalExecutionStatus = "completed"
	ExecutionAborted   ComputationalExecutionStatus = "aborted"
)

// ComputationalPulseCause preserves request provenance while membrane
// potential accumulates across multiple execution steps.
type ComputationalPulseCause struct {
	RequestID    string `json:"request_id"`
	OriginPeerID string `json:"origin_peer_id"`
	TTL          uint16 `json:"ttl"`
}

// ComputationalNeuronState is one neuron's dynamic state at a committed
// execution boundary. Threshold and LeakRate are explicit run parameters;
// they are not silently inferred from topology or an external model.
type ComputationalNeuronState struct {
	NodeID                string                    `json:"node_id"`
	MembranePotential     float64                   `json:"membrane_potential"`
	Threshold             float64                   `json:"threshold"`
	LeakRate              float64                   `json:"leak_rate"`
	RefractoryPeriodSteps uint64                    `json:"refractory_period_steps"`
	RefractoryUntilStep   uint64                    `json:"refractory_until_step"`
	LastSpikeStep         uint64                    `json:"last_spike_step"`
	PendingCauses         []ComputationalPulseCause `json:"pending_causes,omitempty"`
}

// ComputationalSynapseState records execution counters, not a mutable weight.
// Weight changes remain revisions of ComputationalModel behind model:write.
type ComputationalSynapseState struct {
	SynapseID       string `json:"synapse_id"`
	LastUpdateStep  uint64 `json:"last_update_step"`
	SuccessfulFires uint64 `json:"successful_fires"`
}

// ComputationalPulse is a directed, bounded-lifetime signal. A pulse must
// correspond to an edge in the pinned model and is consumed by a later executor.
type ComputationalPulse struct {
	ID           string  `json:"id"`
	RequestID    string  `json:"request_id"`
	OriginPeerID string  `json:"origin_peer_id"`
	SourceNodeID string  `json:"source_node_id"`
	TargetNodeID string  `json:"target_node_id"`
	Intensity    float64 `json:"intensity"`
	TTL          uint16  `json:"ttl"`
	CreatedStep  uint64  `json:"created_step"`
}

// ComputationalExecution is the complete deterministic checkpoint for one
// model run. Every revision pins the exact topology digest and is committed
// only through Entity.RequestTransition.
type ComputationalExecution struct {
	SchemaVersion  uint8                        `json:"schema_version"`
	ID             string                       `json:"id"`
	ModelID        string                       `json:"model_id"`
	ModelRevision  uint64                       `json:"model_revision"`
	ModelDigest    string                       `json:"model_digest"`
	ModelSnapshot  ComputationalModel           `json:"model_snapshot"`
	Revision       uint64                       `json:"revision"`
	PreviousDigest string                       `json:"previous_digest,omitempty"`
	Step           uint64                       `json:"step"`
	Status         ComputationalExecutionStatus `json:"status"`
	Neurons        []ComputationalNeuronState   `json:"neurons"`
	Synapses       []ComputationalSynapseState  `json:"synapses"`
	PendingPulses  []ComputationalPulse         `json:"pending_pulses,omitempty"`
	EvidenceCIDs   []string                     `json:"evidence_cids,omitempty"`
	ContentDigest  string                       `json:"content_digest"`
}

func SealComputationalExecution(execution ComputationalExecution, model ComputationalModel) (ComputationalExecution, error) {
	execution.ModelSnapshot = model
	execution.ModelSnapshot.Nodes = append([]ComputationalNode(nil), model.Nodes...)
	execution.ModelSnapshot.Synapses = append([]ComputationalSynapse(nil), model.Synapses...)
	execution.ModelSnapshot.EvidenceCIDs = append([]string(nil), model.EvidenceCIDs...)
	execution.ModelID = model.ID
	execution.ModelRevision = model.Revision
	execution.ModelDigest = model.ContentDigest
	execution.ID = strings.TrimSpace(execution.ID)
	execution.ModelID = strings.TrimSpace(execution.ModelID)
	execution.Neurons = append([]ComputationalNeuronState(nil), execution.Neurons...)
	for i := range execution.Neurons {
		execution.Neurons[i].PendingCauses = append([]ComputationalPulseCause(nil), execution.Neurons[i].PendingCauses...)
	}
	execution.Synapses = append([]ComputationalSynapseState(nil), execution.Synapses...)
	execution.PendingPulses = append([]ComputationalPulse(nil), execution.PendingPulses...)
	execution.EvidenceCIDs = sortedUniqueModelStrings(execution.EvidenceCIDs)
	for i := range execution.Neurons {
		execution.Neurons[i].PendingCauses = canonicalComputationalPulseCauses(execution.Neurons[i].PendingCauses)
	}
	sort.Slice(execution.Neurons, func(i, j int) bool {
		return execution.Neurons[i].NodeID < execution.Neurons[j].NodeID
	})
	sort.Slice(execution.Synapses, func(i, j int) bool {
		return execution.Synapses[i].SynapseID < execution.Synapses[j].SynapseID
	})
	sort.Slice(execution.PendingPulses, func(i, j int) bool {
		return execution.PendingPulses[i].ID < execution.PendingPulses[j].ID
	})
	execution.ContentDigest = ""
	if err := execution.validate(false); err != nil {
		return ComputationalExecution{}, err
	}
	digest, err := computationalExecutionDigest(execution)
	if err != nil {
		return ComputationalExecution{}, err
	}
	execution.ContentDigest = digest
	return execution, nil
}

func (execution ComputationalExecution) Validate() error {
	if err := execution.validate(true); err != nil {
		return err
	}
	digest, err := computationalExecutionDigest(execution)
	if err != nil {
		return err
	}
	if execution.ContentDigest != digest {
		return fmt.Errorf("per: computational execution content digest mismatch")
	}
	return nil
}

func (execution ComputationalExecution) validate(requireDigest bool) error {
	model := execution.ModelSnapshot
	if err := model.Validate(); err != nil {
		return fmt.Errorf("per: execution model is invalid: %w", err)
	}
	if execution.SchemaVersion != ComputationalExecutionSchemaVersion ||
		strings.TrimSpace(execution.ID) == "" || execution.ID != strings.TrimSpace(execution.ID) ||
		execution.ModelID != model.ID || execution.ModelRevision != model.Revision ||
		execution.ModelDigest != model.ContentDigest || execution.Revision == 0 {
		return fmt.Errorf("per: computational execution identity or pinned model is invalid")
	}
	if execution.Revision == 1 && execution.PreviousDigest != "" {
		return fmt.Errorf("per: initial computational execution cannot have a previous digest")
	}
	if execution.Revision > 1 && !validSHA256Digest(execution.PreviousDigest) {
		return fmt.Errorf("per: later computational execution revision requires a previous digest")
	}
	if requireDigest && !validSHA256Digest(execution.ContentDigest) {
		return fmt.Errorf("per: computational execution requires a SHA-256 content digest")
	}
	switch execution.Status {
	case ExecutionRunning, ExecutionPaused, ExecutionCompleted, ExecutionAborted:
	default:
		return fmt.Errorf("per: computational execution has an invalid status")
	}
	if len(execution.Neurons) != len(model.Nodes) || len(execution.Synapses) != len(model.Synapses) {
		return fmt.Errorf("per: execution state must cover every model node and synapse exactly once")
	}
	nodes := make(map[string]struct{}, len(model.Nodes))
	for _, node := range model.Nodes {
		nodes[node.ID] = struct{}{}
	}
	seenNodes := make(map[string]struct{}, len(execution.Neurons))
	totalPendingCauses := 0
	for _, neuron := range execution.Neurons {
		if _, ok := nodes[neuron.NodeID]; !ok {
			return fmt.Errorf("per: execution contains unknown neuron %q", neuron.NodeID)
		}
		if _, ok := seenNodes[neuron.NodeID]; ok {
			return fmt.Errorf("per: execution contains duplicate neuron %q", neuron.NodeID)
		}
		if math.IsNaN(neuron.MembranePotential) || math.IsInf(neuron.MembranePotential, 0) ||
			math.IsNaN(neuron.Threshold) || math.IsInf(neuron.Threshold, 0) || neuron.Threshold <= 0 ||
			math.IsNaN(neuron.LeakRate) || math.IsInf(neuron.LeakRate, 0) || neuron.LeakRate < 0 || neuron.LeakRate > 1 ||
			neuron.LastSpikeStep > execution.Step {
			return fmt.Errorf("per: neuron %q has invalid dynamic state", neuron.NodeID)
		}
		if neuron.RefractoryPeriodSteps == ^uint64(0) {
			return fmt.Errorf("per: neuron %q refractory period is out of range", neuron.NodeID)
		}
		if neuron.LastSpikeStep == 0 {
			if neuron.RefractoryUntilStep != 0 {
				return fmt.Errorf("per: neuron %q has a refractory deadline without a prior spike", neuron.NodeID)
			}
		} else {
			if neuron.LastSpikeStep > ^uint64(0)-neuron.RefractoryPeriodSteps-1 ||
				neuron.RefractoryUntilStep != neuron.LastSpikeStep+neuron.RefractoryPeriodSteps+1 {
				return fmt.Errorf("per: neuron %q has inconsistent refractory state", neuron.NodeID)
			}
		}
		if execution.Step < neuron.RefractoryUntilStep && neuron.MembranePotential >= neuron.Threshold {
			return fmt.Errorf("per: refractory neuron %q cannot retain a firing-ready membrane potential", neuron.NodeID)
		}
		totalPendingCauses += len(neuron.PendingCauses)
		if totalPendingCauses > maxPendingComputationalCauses {
			return fmt.Errorf("per: execution pending cause limit exceeded")
		}
		seenCauses := make(map[string]struct{}, len(neuron.PendingCauses))
		for _, cause := range neuron.PendingCauses {
			if strings.TrimSpace(cause.RequestID) == "" || strings.TrimSpace(cause.OriginPeerID) == "" ||
				cause.TTL == 0 || cause.TTL > maxComputationalPulseTTL {
				return fmt.Errorf("per: neuron %q has invalid pending pulse cause", neuron.NodeID)
			}
			key := cause.RequestID + "\x00" + cause.OriginPeerID
			if _, exists := seenCauses[key]; exists {
				return fmt.Errorf("per: neuron %q has duplicate pending pulse cause", neuron.NodeID)
			}
			seenCauses[key] = struct{}{}
		}
		seenNodes[neuron.NodeID] = struct{}{}
	}
	edges := make(map[string]struct{}, len(model.Synapses))
	synapseIDs := make(map[string]struct{}, len(model.Synapses))
	for _, synapse := range model.Synapses {
		edges[synapse.From+"\x00"+synapse.To] = struct{}{}
		synapseIDs[synapse.ID] = struct{}{}
	}
	seenSynapses := make(map[string]struct{}, len(execution.Synapses))
	for _, synapse := range execution.Synapses {
		if _, ok := synapseIDs[synapse.SynapseID]; !ok {
			return fmt.Errorf("per: execution contains unknown synapse %q", synapse.SynapseID)
		}
		if _, ok := seenSynapses[synapse.SynapseID]; ok || synapse.LastUpdateStep > execution.Step {
			return fmt.Errorf("per: execution contains duplicate or future synapse state %q", synapse.SynapseID)
		}
		seenSynapses[synapse.SynapseID] = struct{}{}
	}
	if len(execution.PendingPulses) > maxPendingComputationalPulses {
		return fmt.Errorf("per: execution pending pulse limit exceeded")
	}
	seenPulses := make(map[string]struct{}, len(execution.PendingPulses))
	for _, pulse := range execution.PendingPulses {
		if strings.TrimSpace(pulse.ID) == "" || strings.TrimSpace(pulse.RequestID) == "" ||
			strings.TrimSpace(pulse.OriginPeerID) == "" || pulse.TTL == 0 || pulse.TTL > maxComputationalPulseTTL ||
			pulse.CreatedStep > execution.Step || math.IsNaN(pulse.Intensity) || math.IsInf(pulse.Intensity, 0) ||
			pulse.Intensity < 0 || pulse.Intensity > 1 {
			return fmt.Errorf("per: execution contains invalid pulse %q", pulse.ID)
		}
		if _, ok := seenPulses[pulse.ID]; ok {
			return fmt.Errorf("per: execution contains duplicate pulse %q", pulse.ID)
		}
		if _, ok := edges[pulse.SourceNodeID+"\x00"+pulse.TargetNodeID]; !ok {
			return fmt.Errorf("per: pulse %q is not routed over a model synapse", pulse.ID)
		}
		seenPulses[pulse.ID] = struct{}{}
	}
	if len(sortedUniqueModelStrings(execution.EvidenceCIDs)) != len(execution.EvidenceCIDs) {
		return fmt.Errorf("per: execution evidence references must be unique")
	}
	for _, cid := range execution.EvidenceCIDs {
		if strings.TrimSpace(cid) == "" {
			return fmt.Errorf("per: execution evidence reference cannot be empty")
		}
	}
	return nil
}

func canonicalComputationalPulseCauses(causes []ComputationalPulseCause) []ComputationalPulseCause {
	ordered := append([]ComputationalPulseCause(nil), causes...)
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].RequestID != ordered[j].RequestID {
			return ordered[i].RequestID < ordered[j].RequestID
		}
		return ordered[i].OriginPeerID < ordered[j].OriginPeerID
	})
	merged := make([]ComputationalPulseCause, 0, len(ordered))
	for _, cause := range ordered {
		if len(merged) > 0 && merged[len(merged)-1].RequestID == cause.RequestID &&
			merged[len(merged)-1].OriginPeerID == cause.OriginPeerID {
			if cause.TTL < merged[len(merged)-1].TTL {
				merged[len(merged)-1].TTL = cause.TTL
			}
			continue
		}
		merged = append(merged, cause)
	}
	return merged
}

func computationalExecutionDigest(execution ComputationalExecution) (string, error) {
	execution.ContentDigest = ""
	encoded, err := json.Marshal(execution)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func computationalExecutionStateKey(id string) string {
	return computationalExecutionStatePrefix + id
}

// ComputationalExecutionProposal persists a complete checkpoint in an isolated
// PER transition draft. It never performs inference, fires pulses or changes weights.
type ComputationalExecutionProposal struct {
	execution ComputationalExecution
}

func cloneComputationalExecution(execution ComputationalExecution) ComputationalExecution {
	execution.ModelSnapshot.Nodes = append([]ComputationalNode(nil), execution.ModelSnapshot.Nodes...)
	execution.ModelSnapshot.Synapses = append([]ComputationalSynapse(nil), execution.ModelSnapshot.Synapses...)
	execution.ModelSnapshot.EvidenceCIDs = append([]string(nil), execution.ModelSnapshot.EvidenceCIDs...)
	execution.Neurons = append([]ComputationalNeuronState(nil), execution.Neurons...)
	for i := range execution.Neurons {
		execution.Neurons[i].PendingCauses = append([]ComputationalPulseCause(nil), execution.Neurons[i].PendingCauses...)
	}
	execution.Synapses = append([]ComputationalSynapseState(nil), execution.Synapses...)
	execution.PendingPulses = append([]ComputationalPulse(nil), execution.PendingPulses...)
	execution.EvidenceCIDs = append([]string(nil), execution.EvidenceCIDs...)
	return execution
}

func NewComputationalExecutionProposal(execution ComputationalExecution, model ComputationalModel) (ComputationalExecutionProposal, error) {
	if err := model.Validate(); err != nil {
		return ComputationalExecutionProposal{}, fmt.Errorf("per: supplied execution model is invalid: %w", err)
	}
	if execution.ModelSnapshot.ContentDigest != model.ContentDigest {
		return ComputationalExecutionProposal{}, fmt.Errorf("per: execution snapshot does not match supplied model")
	}
	if err := execution.Validate(); err != nil {
		return ComputationalExecutionProposal{}, err
	}
	return ComputationalExecutionProposal{execution: cloneComputationalExecution(execution)}, nil
}

func (proposal ComputationalExecutionProposal) Apply(state *MutableState) error {
	if state == nil {
		return fmt.Errorf("per: execution proposal requires a transition draft")
	}
	execution := proposal.execution
	modelJSON, exists := state.Value(computationalModelStateKey(execution.ModelID))
	if !exists {
		return fmt.Errorf("per: execution model does not exist in this PER entity")
	}
	var model ComputationalModel
	if err := json.Unmarshal([]byte(modelJSON), &model); err != nil {
		return fmt.Errorf("per: decode execution model: %w", err)
	}
	if err := model.Validate(); err != nil {
		return fmt.Errorf("per: stored execution model failed validation: %w", err)
	}
	if model.ID != execution.ModelID {
		return fmt.Errorf("per: execution model state key/ID mismatch")
	}
	if err := execution.Validate(); err != nil {
		return err
	}

	key := computationalExecutionStateKey(execution.ID)
	previousJSON, exists := state.Value(key)
	if !exists {
		if execution.Revision != 1 || execution.PreviousDigest != "" {
			return fmt.Errorf("per: first execution revision must be 1")
		}
		if execution.ModelDigest != model.ContentDigest {
			return fmt.Errorf("per: new execution must pin the current PER model revision")
		}
	} else {
		var previous ComputationalExecution
		if err := json.Unmarshal([]byte(previousJSON), &previous); err != nil {
			return fmt.Errorf("per: stored execution is invalid: %w", err)
		}
		if err := previous.Validate(); err != nil {
			return fmt.Errorf("per: stored execution failed validation: %w", err)
		}
		if previous.ModelDigest != execution.ModelDigest {
			return fmt.Errorf("per: execution cannot change its pinned model")
		}
		if previous.ID != execution.ID || previous.Revision == ^uint64(0) ||
			execution.Revision != previous.Revision+1 || execution.PreviousDigest != previous.ContentDigest {
			return fmt.Errorf("per: execution revision or lineage is stale")
		}
		if previous.Status == ExecutionCompleted || previous.Status == ExecutionAborted {
			return fmt.Errorf("per: terminal execution cannot be revised")
		}
		if execution.Step < previous.Step {
			return fmt.Errorf("per: execution step cannot move backwards")
		}
	}
	encoded, err := json.Marshal(execution)
	if err != nil {
		return err
	}
	state.Set(key, string(encoded))
	return nil
}

func LoadComputationalExecution(snapshot Snapshot, id string) (ComputationalExecution, bool, error) {
	encoded, exists := snapshot.Value(computationalExecutionStateKey(strings.TrimSpace(id)))
	if !exists {
		return ComputationalExecution{}, false, nil
	}
	var execution ComputationalExecution
	if err := json.Unmarshal([]byte(encoded), &execution); err != nil {
		return ComputationalExecution{}, true, fmt.Errorf("per: decode computational execution: %w", err)
	}
	if err := execution.Validate(); err != nil {
		return ComputationalExecution{}, true, err
	}
	return execution, true, nil
}

func ListComputationalExecutions(snapshot Snapshot) ([]ComputationalExecution, error) {
	executions := make([]ComputationalExecution, 0)
	for _, key := range snapshot.SortedKeys() {
		if !strings.HasPrefix(key, computationalExecutionStatePrefix) {
			continue
		}
		id := strings.TrimPrefix(key, computationalExecutionStatePrefix)
		if id == "" {
			return nil, fmt.Errorf("per: computational execution state key has an empty ID")
		}
		encoded, exists := snapshot.Value(key)
		if !exists {
			return nil, fmt.Errorf("per: computational execution state changed during inspection")
		}
		var execution ComputationalExecution
		if err := json.Unmarshal([]byte(encoded), &execution); err != nil {
			return nil, fmt.Errorf("per: decode execution %q: %w", id, err)
		}
		if execution.ID != id {
			return nil, fmt.Errorf("per: execution state key/ID mismatch for %q", id)
		}
		if err := execution.Validate(); err != nil {
			return nil, fmt.Errorf("per: execution %q failed validation: %w", id, err)
		}
		executions = append(executions, execution)
	}
	sort.Slice(executions, func(i, j int) bool {
		return executions[i].ID < executions[j].ID
	})
	return executions, nil
}
