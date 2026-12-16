package arkea

import (
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func validGraphCompositionContract() GraphCompositionContract {
	return GraphCompositionContract{
		ParentCapabilityID: "parent-composite",
		ParentInputs: []GraphCompositionPort{{ID: "source", DataType: "record", Required: true}},
		ParentOutputs: []GraphCompositionPort{{ID: "result", DataType: "report", Required: true}},
		Components: []GraphCompositionComponent{
			{
				CapabilityID: "normalizer",
				Inputs: []GraphCompositionPort{{ID: "raw", DataType: "record", Required: true}},
				Outputs: []GraphCompositionPort{{ID: "normalized", DataType: "record"}},
			},
			{
				CapabilityID: "analyzer",
				Inputs: []GraphCompositionPort{{ID: "input", DataType: "record", Required: true}},
				Outputs: []GraphCompositionPort{{ID: "report", DataType: "report"}},
			},
		},
		Bindings: []GraphCompositionBinding{
			{FromPortID: "source", ToCapabilityID: "normalizer", ToPortID: "raw"},
			{FromCapabilityID: "normalizer", FromPortID: "normalized", ToCapabilityID: "analyzer", ToPortID: "input"},
			{FromCapabilityID: "analyzer", FromPortID: "report", ToPortID: "result"},
		},
		RequiredConstraintIDs:  []string{"privacy", "retention"},
		PreservedConstraintIDs: []string{"privacy", "retention"},
	}
}

func TestValidateGraphCompositionAcceptsCompleteTypedAcyclicComposition(t *testing.T) {
	result, err := ValidateGraphComposition(validGraphCompositionContract())
	if err != nil {
		t.Fatal(err)
	}
	if result.Value != per.ZyrionTrue || !result.Complete {
		t.Fatalf("complete composition was not accepted structurally: %+v", result)
	}
}

func TestValidateGraphCompositionKeepsMissingCoverageIndeterminate(t *testing.T) {
	contract := validGraphCompositionContract()
	contract.Bindings = contract.Bindings[:2]
	contract.PreservedConstraintIDs = []string{"privacy"}
	result, err := ValidateGraphComposition(contract)
	if err != nil {
		t.Fatal(err)
	}
	if result.Value != per.ZyrionIndeterminate || result.Complete ||
		len(result.MissingBindings) == 0 || len(result.MissingConstraints) == 0 {
		t.Fatalf("incomplete composition did not remain Indeterminate: %+v", result)
	}
}

func TestValidateGraphCompositionRejectsIncompatiblePortTypes(t *testing.T) {
	contract := validGraphCompositionContract()
	contract.Components[1].Inputs[0].DataType = "image"
	result, err := ValidateGraphComposition(contract)\n\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n\tif result.Value != per.ZyrionFalse || len(result.Violations) == 0 {\n\t\tt.Fatalf("incompatible component port types were not rejected: %+v", result)\n\t}
}

func TestValidateGraphCompositionRejectsDependencyCycles(t *testing.T) {
	contract := validGraphCompositionContract()
	contract.Bindings = append(contract.Bindings,
		GraphCompositionBinding{FromCapabilityID: "analyzer", FromPortID: "report", ToCapabilityID: "normalizer", ToPortID: "raw"},
	)
	if _, err := ValidateGraphComposition(contract); err == nil {
		t.Fatal("cycle binding should fail type validation before cycle detection")
	}
	contract.Components[0].Inputs[0].DataType = "report"
	contract.ParentInputs[0].DataType = "report"
	contract.Components[1].Outputs[0].DataType = "record"
	contract.ParentOutputs[0].DataType = "report"
	result, err := ValidateGraphComposition(contract)
	if err != nil {
		t.Fatal(err)
	}
	if result.Value != per.ZyrionFalse || len(result.Violations) == 0 {
		t.Fatalf("cyclic composition was not rejected: %+v", result)
	}
}

func TestValidateGraphCompositionRejectsMultipleDrivers(t *testing.T) {
	contract := validGraphCompositionContract()
	contract.Bindings = append(contract.Bindings,
		GraphCompositionBinding{FromPortID: "source", ToCapabilityID: "normalizer", ToPortID: "raw"},
	)
	if _, err := ValidateGraphComposition(contract); err == nil {
		t.Fatal("multiple drivers for a component input were accepted")
	}
}
