package per

import (
	"math"
	"testing"
)

func computationalStepFixture(t *testing.T) (ComputationalModel, ComputationalExecution) {
	t.Helper()
	model := testComputationalModel()
	execution := testComputationalExecution(model)
	for i := range execution.Neurons {
		if execution.Neurons[i].NodeID == "hidden" {
			execution.Neurons[i].MembranePotential = 0
			execution.Neurons[i].Threshold = 0.6
			execution.Neurons[i].LeakRate = 0
			execution.Neurons[i].RefractoryPeriodSteps = 1
		}
	}
	execution, err := SealComputationalExecution(execution, model)
	if err != nil {
		t.Fatal(err)
	}
	return model, execution
}

func addComputationalInputPulse(t *testing.T, execution ComputationalExecution, model ComputationalModel, id string, intensity float64, ttl uint16) ComputationalExecution {
	t.Helper()
	next := cloneComputationalExecution(execution)
	next.Revision++
	next.PreviousDigest = execution.ContentDigest
	next.PendingPulses = append(next.PendingPulses, ComputationalPulse{
		ID: id, RequestID: "request-1", OriginPeerID: "peer-origin",
		SourceNodeID: "input", TargetNodeID: "hidden",
		Intensity: intensity, TTL: ttl, CreatedStep: execution.Step,
	})
	sealed, err := SealComputationalExecution(next, model)
	if err != nil {
		t.Fatal(err)
	}
	return sealed
}

func TestAdvanceComputationalExecutionAccumulatesCausalityAndPropagatesWeightedPulse(t *testing.T) {
	model, execution := computationalStepFixture(t)
	execution = addComputationalInputPulse(t, execution, model, "pulse-a", 0.4, 4)

	first, firstResult, err := AdvanceComputationalExecution(execution)
	if err != nil {
		t.Fatal(err)
	}
	if first.Step != 1 || first.Revision != execution.Revision+1 ||
		len(firstResult.FiredNodeIDs) != 0 || len(first.PendingPulses) != 0 {
		t.Fatalf("first step unexpectedly fired: state=%+v result=%+v", first, firstResult)
	}
	hidden, ok := neuronState(first, "hidden")
	if !ok || math.Abs(hidden.MembranePotential-0.4) > 1e-12 ||
		len(hidden.PendingCauses) != 1 || hidden.PendingCauses[0].RequestID != "request-1" {
		t.Fatalf("first step did not preserve membrane and pulse cause: %+v", hidden)
	}

	secondInput := addComputationalInputPulse(t, first, model, "pulse-b", 0.3, 4)
	second, result, err := AdvanceComputationalExecution(secondInput)
	if err != nil {
		t.Fatal(err)
	}
	if second.Step != 2 || len(result.FiredNodeIDs) != 1 || result.FiredNodeIDs[0] != "hidden" {
		t.Fatalf("second step did not fire hidden neuron: %+v", result)
	}
	if len(result.EmittedPulses) != 1 {
		t.Fatalf("emitted pulses=%d, want 1: %+v", len(result.EmittedPulses), result)
	}
	pulse := result.EmittedPulses[0]
	if pulse.SourceNodeID != "hidden" || pulse.TargetNodeID != "output" ||
		pulse.RequestID != "request-1" || pulse.OriginPeerID != "peer-origin" ||
		pulse.TTL != 3 || math.Abs(pulse.Intensity-0.49) > 1e-12 {
		t.Fatalf("unexpected propagated pulse: %+v", pulse)
	}
	hidden, _ = neuronState(second, "hidden")
	if hidden.MembranePotential != 0 || hidden.LastSpikeStep != 2 ||
		hidden.RefractoryUntilStep != 4 || len(hidden.PendingCauses) != 0 {
		t.Fatalf("firing did not reset membrane and establish refractory state: %+v", hidden)
	}
	synapse, ok := synapseState(second, "s2")
	if !ok || synapse.SuccessfulFires != 1 || synapse.LastUpdateStep != 2 {
		t.Fatalf("outgoing synapse state was not advanced: %+v", synapse)
	}
	if result.ContentDigest == "" || result.NextExecutionDigest != second.ContentDigest {
		t.Fatal("step result is missing its deterministic digests")
	}
}

func TestAdvanceComputationalExecutionDropsPulsesDuringRefractoryPeriod(t *testing.T) {
	model, execution := computationalStepFixture(t)
	for i := range execution.Neurons {
		if execution.Neurons[i].NodeID == "hidden" {
			execution.Neurons[i].LastSpikeStep = 1
			execution.Neurons[i].RefractoryPeriodSteps = 2
			execution.Neurons[i].RefractoryUntilStep = 4
		}
	}
	execution.Step = 2
	execution, err := SealComputationalExecution(execution, model)
	if err != nil {
		t.Fatal(err)
	}
	execution = addComputationalInputPulse(t, execution, model, "refractory-pulse", 0.9, 3)
	next, result, err := AdvanceComputationalExecution(execution)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.DroppedRefractoryPulseIDs) != 1 || result.DroppedRefractoryPulseIDs[0] != "refractory-pulse" {
		t.Fatalf("refractory pulse was not explicitly dropped: %+v", result)
	}
	hidden, _ := neuronState(next, "hidden")
	if hidden.MembranePotential != 0 || len(hidden.PendingCauses) != 0 || len(result.FiredNodeIDs) != 0 {
		t.Fatalf("refractory neuron integrated a pulse: %+v", hidden)
	}
}

func TestAdvanceComputationalExecutionIsDeterministicAndDoesNotMutateInput(t *testing.T) {
	model, execution := computationalStepFixture(t)
	execution = addComputationalInputPulse(t, execution, model, "deterministic-pulse", 0.8, 3)
	before := execution.ContentDigest
	first, firstResult, err := AdvanceComputationalExecution(execution)
	if err != nil {
		t.Fatal(err)
	}
	second, secondResult, err := AdvanceComputationalExecution(execution)
	if err != nil {
		t.Fatal(err)
	}
	if execution.ContentDigest != before {
		t.Fatal("pure step mutated its input execution")
	}
	if first.ContentDigest != second.ContentDigest || firstResult.ContentDigest != secondResult.ContentDigest {
		t.Fatal("identical inputs produced different step results")
	}
}

func TestAdvanceComputationalExecutionAppliesDiscreteLeakAndRequiresRunningStatus(t *testing.T) {
	model, execution := computationalStepFixture(t)
	for i := range execution.Neurons {
		if execution.Neurons[i].NodeID == "hidden" {
			execution.Neurons[i].MembranePotential = 0.5
			execution.Neurons[i].LeakRate = 0.1
		}
	}
	execution, err := SealComputationalExecution(execution, model)
	if err != nil {
		t.Fatal(err)
	}
	next, _, err := AdvanceComputationalExecution(execution)
	if err != nil {
		t.Fatal(err)
	}
	hidden, _ := neuronState(next, "hidden")
	want := 0.5 * math.Exp(-0.1)
	if math.Abs(hidden.MembranePotential-want) > 1e-12 {
		t.Fatalf("leaked membrane=%f, want %f", hidden.MembranePotential, want)
	}
	paused := next
	paused.Status = ExecutionPaused
	paused, err = SealComputationalExecution(paused, model)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := AdvanceComputationalExecution(paused); err == nil {
		t.Fatal("paused execution advanced")
	}
}

func neuronState(execution ComputationalExecution, id string) (ComputationalNeuronState, bool) {
	for _, neuron := range execution.Neurons {
		if neuron.NodeID == id {
			return neuron, true
		}
	}
	return ComputationalNeuronState{}, false
}

func synapseState(execution ComputationalExecution, id string) (ComputationalSynapseState, bool) {
	for _, synapse := range execution.Synapses {
		if synapse.SynapseID == id {
			return synapse, true
		}
	}
	return ComputationalSynapseState{}, false
}
