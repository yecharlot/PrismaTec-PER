package arkea

import "testing"

func TestSelectIntellectualEngineRequiresExactContract(t *testing.T) {
	engines := []EngineDescriptor{
		{ID: "relational-v1", Version: 1, Nature: NatureRelationalInference, Capabilities: []string{"horn-closure"}, RequiredInputs: []string{"facts", "rules"}, Produces: []string{"derivations"}, EvidenceCIDs: []string{"evidence:1"}},
		{ID: "relational-v2", Version: 2, Nature: NatureRelationalInference, Capabilities: []string{"horn-closure", "zyrion"}, RequiredInputs: []string{"facts", "rules"}, Produces: []string{"derivations", "contradictions"}, EvidenceCIDs: []string{"evidence:2"}},
	}
	need := EngineNeed{Nature: NatureRelationalInference, RequiredCapabilities: []string{"horn-closure", "zyrion"}, AvailableInputs: []string{"facts", "rules"}, RequiredOutputs: []string{"derivations", "contradictions"}}
	got, err := SelectIntellectualEngine(need, engines)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Eligible || got.Selected.ID != "relational-v2" {
		t.Fatalf("unexpected selection: %+v", got)
	}
}

func TestSelectIntellectualEngineDoesNotGuessAcrossNatures(t *testing.T) {
	engine := EngineDescriptor{ID: "relational", Version: 1, Nature: NatureRelationalInference, Capabilities: []string{"horn"}, RequiredInputs: []string{"facts"}, Produces: []string{"derivations"}, EvidenceCIDs: []string{"evidence"}}
	got, err := SelectIntellectualEngine(EngineNeed{Nature: NatureStructuralAnalysis, RequiredCapabilities: []string{"horn"}, AvailableInputs: []string{"facts"}, RequiredOutputs: []string{"derivations"}}, []EngineDescriptor{engine})
	if err != nil {
		t.Fatal(err)
	}
	if got.Eligible {
		t.Fatal("engine of a different intellectual nature was selected")
	}
}
