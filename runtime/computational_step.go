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

type ComputationalStepResult struct {
	ExecutionID               string               `json:"execution_id"`
	FromRevision              uint64               `json:"from_revision"`
	ToRevision                uint64               `json:"to_revision"`
	Step                      uint64               `json:"step"`
	ConsumedPulseIDs          []string             `json:"consumed_pulse_ids"`
	DroppedRefractoryPulseIDs []string             `json:"dropped_refractory_pulse_ids,omitempty"`
	FiredNodeIDs              []string             `json:"fired_node_ids"`
	UnattributedFiringNodeIDs []string             `json:"unattributed_firing_node_ids,omitempty"`
	EmittedPulses             []ComputationalPulse `json:"emitted_pulses,omitempty"`
	NextExecutionDigest       string               `json:"next_execution_digest"`
	ContentDigest             string               `json:"content_digest"`
}

// AdvanceComputationalExecution deterministically calculates one synchronous
// graph step. It returns a sealed checkpoint proposal; it never commits PER state.
func AdvanceComputationalExecution(execution ComputationalExecution) (ComputationalExecution, ComputationalStepResult, error) {
	if err := execution.Validate(); err != nil {
		return ComputationalExecution{}, ComputationalStepResult{}, fmt.Errorf("per: cannot advance invalid execution: %w", err)
	}
	if execution.Status != ExecutionRunning {
		return ComputationalExecution{}, ComputationalStepResult{}, fmt.Errorf("per: only a running execution can advance")
	}
	if execution.Step == ^uint64(0) || execution.Revision == ^uint64(0) {
		return ComputationalExecution{}, ComputationalStepResult{}, fmt.Errorf("per: computational execution step or revision exhausted")
	}

	next := cloneComputationalExecution(execution)
	nextStep := execution.Step + 1
	neurons := make(map[string]*ComputationalNeuronState, len(next.Neurons))
	for i := range next.Neurons {
		neuron := &next.Neurons[i]
		neurons[neuron.NodeID] = neuron
		neuron.MembranePotential *= math.Exp(-neuron.LeakRate)
		if math.IsNaN(neuron.MembranePotential) || math.IsInf(neuron.MembranePotential, 0) {
			return ComputationalExecution{}, ComputationalStepResult{}, fmt.Errorf("per: neuron %q membrane potential became non-finite during leak", neuron.NodeID)
		}
	}

	result := ComputationalStepResult{
		ExecutionID:      execution.ID,
		FromRevision:     execution.Revision,
		ToRevision:       execution.Revision + 1,
		Step:             nextStep,
		ConsumedPulseIDs: make([]string, 0, len(execution.PendingPulses)),
		FiredNodeIDs:     make([]string, 0),
	}
	for _, pulse := range execution.PendingPulses {
		result.ConsumedPulseIDs = append(result.ConsumedPulseIDs, pulse.ID)
		target := neurons[pulse.TargetNodeID]
		if target == nil {
			return ComputationalExecution{}, ComputationalStepResult{}, fmt.Errorf("per: pulse %q target disappeared from pinned topology", pulse.ID)
		}
		if nextStep < target.RefractoryUntilStep {
			result.DroppedRefractoryPulseIDs = append(result.DroppedRefractoryPulseIDs, pulse.ID)
			continue
		}
		target.MembranePotential += pulse.Intensity
		if math.IsNaN(target.MembranePotential) || math.IsInf(target.MembranePotential, 0) {
			return ComputationalExecution{}, ComputationalStepResult{}, fmt.Errorf("per: neuron %q membrane potential overflowed", target.NodeID)
		}
		target.PendingCauses = append(target.PendingCauses, ComputationalPulseCause{
			RequestID: pulse.RequestID, OriginPeerID: pulse.OriginPeerID, TTL: pulse.TTL,
		})
	}
	for i := range next.Neurons {
		next.Neurons[i].PendingCauses = canonicalComputationalPulseCauses(next.Neurons[i].PendingCauses)
	}

	fired := make(map[string]float64)
	firedCauses := make(map[string][]ComputationalPulseCause)
	for i := range next.Neurons {
		neuron := &next.Neurons[i]
		if nextStep < neuron.RefractoryUntilStep || neuron.MembranePotential < neuron.Threshold {
			continue
		}
		strength := math.Max(0, math.Min(1, neuron.MembranePotential))
		neuron.MembranePotential = 0
		neuron.LastSpikeStep = nextStep
		if neuron.RefractoryPeriodSteps >= ^uint64(0)-nextStep {
			return ComputationalExecution{}, ComputationalStepResult{}, fmt.Errorf("per: neuron %q refractory deadline overflow", neuron.NodeID)
		}
		neuron.RefractoryUntilStep = nextStep + neuron.RefractoryPeriodSteps + 1
		fired[neuron.NodeID] = strength
		firedCauses[neuron.NodeID] = append([]ComputationalPulseCause(nil), neuron.PendingCauses...)
		neuron.PendingCauses = nil
		result.FiredNodeIDs = append(result.FiredNodeIDs, neuron.NodeID)
		if len(firedCauses[neuron.NodeID]) == 0 {
			result.UnattributedFiringNodeIDs = append(result.UnattributedFiringNodeIDs, neuron.NodeID)
		}
	}

	emitted := make([]ComputationalPulse, 0)
	synapseState := make(map[string]*ComputationalSynapseState, len(next.Synapses))
	for i := range next.Synapses {
		synapseState[next.Synapses[i].SynapseID] = &next.Synapses[i]
	}
	for _, synapse := range next.ModelSnapshot.Synapses {
		strength, didFire := fired[synapse.From]
		if !didFire {
			continue
		}
		nodeCauses := firedCauses[synapse.From]
		propagatable := 0
		for _, cause := range nodeCauses {
			if cause.TTL > 1 {
				propagatable++
			}
		}
		if propagatable == 0 {
			continue
		}
		for _, cause := range nodeCauses {
			if cause.TTL <= 1 {
				continue
			}
			intensity := strength * synapse.Weight / float64(propagatable)
			if intensity <= 0 {
				continue
			}
			pulse := ComputationalPulse{
				ID:           computationalPulseID(execution.ID, execution.ContentDigest, nextStep, synapse.ID, cause.RequestID, cause.OriginPeerID),
				RequestID:    cause.RequestID,
				OriginPeerID: cause.OriginPeerID,
				SourceNodeID: synapse.From,
				TargetNodeID: synapse.To,
				Intensity:    intensity,
				TTL:          cause.TTL - 1,
				CreatedStep:  nextStep,
			}
			emitted = append(emitted, pulse)
			state := synapseState[synapse.ID]
			if state.SuccessfulFires == ^uint64(0) {
				return ComputationalExecution{}, ComputationalStepResult{}, fmt.Errorf("per: synapse %q successful-fire counter exhausted", synapse.ID)
			}
			state.SuccessfulFires++
			state.LastUpdateStep = nextStep
		}
	}
	if len(emitted) > maxPendingComputationalPulses {
		return ComputationalExecution{}, ComputationalStepResult{}, fmt.Errorf("per: computational step exceeds pending pulse limit")
	}
	sort.Slice(emitted, func(i, j int) bool { return emitted[i].ID < emitted[j].ID })
	sort.Strings(result.ConsumedPulseIDs)
	sort.Strings(result.DroppedRefractoryPulseIDs)
	sort.Strings(result.FiredNodeIDs)
	sort.Strings(result.UnattributedFiringNodeIDs)

	next.Step = nextStep
	next.Revision++
	next.PreviousDigest = execution.ContentDigest
	next.PendingPulses = emitted
	sealed, err := SealComputationalExecution(next, execution.ModelSnapshot)
	if err != nil {
		return ComputationalExecution{}, ComputationalStepResult{}, fmt.Errorf("per: seal next execution checkpoint: %w", err)
	}
	result.EmittedPulses = append([]ComputationalPulse(nil), sealed.PendingPulses...)
	result.NextExecutionDigest = sealed.ContentDigest
	result.ContentDigest, err = computationalStepResultDigest(result)
	if err != nil {
		return ComputationalExecution{}, ComputationalStepResult{}, err
	}
	return sealed, result, nil
}

func computationalPulseID(executionID, parentDigest string, step uint64, synapseID, requestID, originPeerID string) string {
	value := strings.Join([]string{executionID, parentDigest, fmt.Sprint(step), synapseID, requestID, originPeerID}, "\x00")
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

func computationalStepResultDigest(result ComputationalStepResult) (string, error) {
	result.ContentDigest = ""
	encoded, err := json.Marshal(result)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}
