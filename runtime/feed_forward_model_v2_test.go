package per

import (
	"math"
	"testing"
)

func validFeedForwardV2Fixture(t *testing.T) FeedForwardModelV2 {
	t.Helper()
	model, err := SealFeedForwardModelV2(FeedForwardModelV2{
		SchemaVersion: FeedForwardModelSchemaVersion,
		Profile:       FeedForwardProfile,
		ID:            "ff-classifier",
		Revision:      1,
		Nodes: []ComputationalNode{
			{ID: "input-a", Role: ComputationalInput, Activation: ActivationIdentity},
			{ID: "hidden", Role: ComputationalHidden, Activation: ActivationSigmoid},
			{ID: "output", Role: ComputationalOutput, Activation: ActivationIdentity},
		},
		Synapses: []ComputationalSynapse{
			{ID: "edge-a", From: "input-a", To: "hidden", Weight: 0.4},
			{ID: "edge-b", From: "hidden", To: "output", Weight: 0.8},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return model
}

func TestFeedForwardV2SealAndPlanAreCanonical(t *testing.T) {
	model := validFeedForwardV2Fixture(t)
	plan, err := ValidateFeedForwardModelV2(model)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.NodeOrder) != 3 || plan.NodeOrder[0] != "input-a" ||
		plan.NodeOrder[1] != "hidden" || plan.NodeOrder[2] != "output" || plan.Depth != 3 {
		t.Fatalf("unexpected topological plan: %+v", plan)
	}
	reordered, err := SealFeedForwardModelV2(FeedForwardModelV2{
		SchemaVersion: model.SchemaVersion, Profile: model.Profile, ID: model.ID, Revision: model.Revision,
		Nodes:    []ComputationalNode{model.Nodes[2], model.Nodes[0], model.Nodes[1]},
		Synapses: []ComputationalSynapse{model.Synapses[1], model.Synapses[0]},
	})
	if err != nil {
		t.Fatal(err)
	}
	if reordered.ContentDigest != model.ContentDigest {
		t.Fatal("input array order changed v2 digest")
	}
}

func TestFeedForwardV2RejectsInvalidGraphAndProfile(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*FeedForwardModelV2)
	}{
		{"unknown profile", func(m *FeedForwardModelV2) {
			m.Profile = "integrate_and_fire"
		}},
		{"input activation", func(m *FeedForwardModelV2) {
			for i := range m.Nodes {
				if m.Nodes[i].Role == ComputationalInput {
					m.Nodes[i].Activation = ActivationSigmoid
					return
				}
			}
		}},
		{"cycle", func(m *FeedForwardModelV2) {
			m.Nodes = append(m.Nodes, ComputationalNode{ID: "hidden-2", Role: ComputationalHidden, Activation: ActivationIdentity})
			m.Synapses = append(m.Synapses, ComputationalSynapse{ID: "edge-cycle-a", From: "hidden", To: "hidden-2", Weight: 0.2}, ComputationalSynapse{ID: "edge-cycle-b", From: "hidden-2", To: "hidden", Weight: 0.2})
		}},
		{"dangling endpoint", func(m *FeedForwardModelV2) {
			m.Synapses[0].To = "missing"
		}},
		{"negative weight", func(m *FeedForwardModelV2) {
			m.Synapses[0].Weight = -0.01
		}},
		{"nonfinite weight", func(m *FeedForwardModelV2) {
			m.Synapses[0].Weight = math.NaN()
		}},
		{"duplicate node", func(m *FeedForwardModelV2) {
			m.Nodes = append(m.Nodes, m.Nodes[0])
		}},
		{"output edge", func(m *FeedForwardModelV2) {
			m.Synapses[0].From = "output"
		}},
		{"orphan node", func(m *FeedForwardModelV2) {
			m.Nodes = append(m.Nodes, ComputationalNode{ID: "orphan", Role: ComputationalHidden, Activation: ActivationIdentity})
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model := validFeedForwardV2Fixture(t)
			tc.mutate(&model)
			model.ContentDigest = ""
			if _, err := ValidateFeedForwardModelV2(model); err == nil {
				t.Fatal("invalid model was accepted")
			}
		})
	}
}

func TestFeedForwardV2DigestDetectsTamperingAndLineage(t *testing.T) {
	model := validFeedForwardV2Fixture(t)
	tampered := model
	tampered.Nodes = append([]ComputationalNode(nil), model.Nodes...)
	tampered.Nodes[1].Activation = ActivationTanh
	if err := tampered.Validate(); err == nil {
		t.Fatal("tampered model passed digest validation")
	}

	next := model
	next.Revision = 2
	next.PreviousDigest = model.ContentDigest
	next, err := SealFeedForwardModelV2(next)
	if err != nil {
		t.Fatal(err)
	}
	if err := next.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestFeedForwardV2ResourceLimitsFailClosed(t *testing.T) {
	model := validFeedForwardV2Fixture(t)
	model.Nodes = make([]ComputationalNode, MaxFeedForwardNodes+1)
	for i := range model.Nodes {
		model.Nodes[i] = ComputationalNode{ID: string(rune(0x1000 + i)), Role: ComputationalHidden, Activation: ActivationIdentity}
	}
	if _, err := ValidateFeedForwardModelV2(model); err == nil {
		t.Fatal("node limit was not enforced")
	}
}

func TestFeedForwardV2DigestValidationIgnoresArrayOrder(t *testing.T) {
	model := validFeedForwardV2Fixture(t)
	model.Nodes[0], model.Nodes[2] = model.Nodes[2], model.Nodes[0]
	model.Synapses[0], model.Synapses[1] = model.Synapses[1], model.Synapses[0]
	if err := model.Validate(); err != nil {
		t.Fatalf("permuted arrays changed canonical digest: %v", err)
	}
}

func TestFeedForwardV2SealRejectsDuplicateEvidence(t *testing.T) {
	model := validFeedForwardV2Fixture(t)
	model.EvidenceCIDs = []string{"bafy-example", "bafy-example"}
	if _, err := SealFeedForwardModelV2(model); err == nil {
		t.Fatal("duplicate evidence references were silently accepted")
	}
}
