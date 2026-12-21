package per

import (
	"math"
	"testing"
)

func TestEvaluateComputationalModelIsDeterministicAndTraced(t *testing.T) {
	model, err := SealComputationalModel(ComputationalModel{
		SchemaVersion: ComputationalModelSchemaVersion,
		ID:            "feed-forward-test",
		Revision:      1,
		Nodes: []ComputationalNode{
			{ID: "x", Role: ComputationalInput, Activation: ActivationIdentity},
			{ID: "y", Role: ComputationalInput, Activation: ActivationIdentity},
			{ID: "hidden", Role: ComputationalHidden, Activation: ActivationIdentity},
			{ID: "output", Role: ComputationalOutput, Activation: ActivationSigmoid},
		},
		Synapses: []ComputationalSynapse{
			{ID: "x-hidden", From: "x", To: "hidden", Weight: 0.5},
			{ID: "y-hidden", From: "y", To: "hidden", Weight: 0.25},
			{ID: "hidden-output", From: "hidden", To: "output", Weight: 1},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	inputs := map[string]float64{"y": 2, "x": 1}
	first, err := EvaluateComputationalModel(model, inputs)
	if err != nil {
		t.Fatal(err)
	}
	second, err := EvaluateComputationalModel(model, map[string]float64{"x": 1, "y": 2})
	if err != nil {
		t.Fatal(err)
	}
	if first.Digest == "" || first.Digest != second.Digest {
		t.Fatalf("inference digest is not deterministic: %q != %q", first.Digest, second.Digest)
	}
	if len(first.Trace) != 4 {
		t.Fatalf("trace length = %d, want 4", len(first.Trace))
	}
	if first.Trace[2].NodeID != "hidden" || math.Abs(first.Trace[2].Activation-1) > 1e-12 {
		t.Fatalf("hidden trace = %+v", first.Trace[2])
	}
	want := 1 / (1 + math.Exp(-1))
	if math.Abs(first.Outputs["output"]-want) > 1e-12 {
		t.Fatalf("output = %.15f, want %.15f", first.Outputs["output"], want)
	}
	if first.ModelDigest != model.ContentDigest || first.ModelRevision != model.Revision {
		t.Fatalf("result lineage = %+v", first)
	}
}

func TestEvaluateComputationalModelRejectsInvalidInputsAndCycles(t *testing.T) {
	model := testComputationalModel()
	if _, err := EvaluateComputationalModel(model, map[string]float64{}); err == nil {
		t.Fatal("missing input was accepted")
	}
	if _, err := EvaluateComputationalModel(model, map[string]float64{"input": 1, "extra": 2}); err == nil {
		t.Fatal("unexpected input was accepted")
	}
	if _, err := EvaluateComputationalModel(model, map[string]float64{"input": math.NaN()}); err == nil {
		t.Fatal("non-finite input was accepted")
	}

	cyclic, err := SealComputationalModel(ComputationalModel{
		SchemaVersion: ComputationalModelSchemaVersion,
		ID:            "cyclic-model",
		Revision:      1,
		Nodes: []ComputationalNode{
			{ID: "input", Role: ComputationalInput, Activation: ActivationIdentity},
			{ID: "hidden-a", Role: ComputationalHidden, Activation: ActivationIdentity},
			{ID: "hidden-b", Role: ComputationalHidden, Activation: ActivationIdentity},
			{ID: "output", Role: ComputationalOutput, Activation: ActivationIdentity},
		},
		Synapses: []ComputationalSynapse{
			{ID: "in-a", From: "input", To: "hidden-a", Weight: 0.5},
			{ID: "a-b", From: "hidden-a", To: "hidden-b", Weight: 0.5},
			{ID: "b-a", From: "hidden-b", To: "hidden-a", Weight: 0.5},
			{ID: "b-out", From: "hidden-b", To: "output", Weight: 0.5},
		},
	})
	if err != nil {
		t.Fatalf("seal cyclic topology for evaluator test: %v", err)
	}
	if _, err := EvaluateComputationalModel(cyclic, map[string]float64{"input": 1}); err == nil {
		t.Fatal("cyclic topology was evaluated as feed-forward")
	}
}
