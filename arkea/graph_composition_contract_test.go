package arkea

import (
	"strings"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func validGraphCompositionContract() GraphCompositionContract {
	return GraphCompositionContract{
		ParentCapabilityID: "parent-composite",
		ParentInputs:       []GraphCompositionPort{{ID: "source", DataType: "record", Required: true}},
		ParentOutputs:      []GraphCompositionPort{{ID: "result", DataType: "report", Required: true}},
		Components: []GraphCompositionComponent{
			{
				CapabilityID: "normalizer",
				Inputs:       []GraphCompositionPort{{ID: "raw", DataType: "record", Required: true}},
				Outputs:      []GraphCompositionPort{{ID: "normalized", DataType: "record"}},
			},
			{
				CapabilityID: "analyzer",
				Inputs:       []GraphCompositionPort{{ID: "input", DataType: "record", Required: true}},
				Outputs:      []GraphCompositionPort{{ID: "report", DataType: "report"}},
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
	result, err := ValidateGraphComposition(contract)
	if err != nil {
		t.Fatal(err)
	}
	if result.Value != per.ZyrionFalse || len(result.Violations) == 0 {
		t.Fatalf("incompatible component port types were not rejected: %+v", result)
	}
}

func TestValidateGraphCompositionKeepsRequiredChildOutputIndeterminate(t *testing.T) {
	contract := validGraphCompositionContract()
	contract.Components[0].Outputs = append(contract.Components[0].Outputs,
		GraphCompositionPort{ID: "audit", DataType: "audit", Required: true},
	)
	result, err := ValidateGraphComposition(contract)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, missing := range result.MissingBindings {
		if missing == "component-output.normalizer.audit" {
			found = true
		}
	}
	if result.Value != per.ZyrionIndeterminate || result.Complete || !found {
		t.Fatalf("unwired required child output was treated as complete: %+v", result)
	}
}

func TestValidateGraphCompositionRejectsDependencyCycles(t *testing.T) {
	contract := validGraphCompositionContract()
	contract.ParentInputs[0].DataType = "record"
	contract.Components[0].Inputs[0].DataType = "report"
	contract.Components[1].Inputs = append(contract.Components[1].Inputs, GraphCompositionPort{ID: "seed", DataType: "record", Required: true})
	contract.Bindings = []GraphCompositionBinding{
		{FromPortID: "source", ToCapabilityID: "analyzer", ToPortID: "seed"},
		{FromCapabilityID: "normalizer", FromPortID: "normalized", ToCapabilityID: "analyzer", ToPortID: "input"},
		{FromCapabilityID: "analyzer", FromPortID: "report", ToCapabilityID: "normalizer", ToPortID: "raw"},
		{FromCapabilityID: "analyzer", FromPortID: "report", ToPortID: "result"},
	}
	result, err := ValidateGraphComposition(contract)
	if err != nil {
		t.Fatal(err)
	}
	if result.Value != per.ZyrionFalse || len(result.Violations) == 0 || !strings.Contains(result.Violations[0], "cycle") {
		t.Fatalf("cyclic composition was not rejected: %+v", result)
	}
}

func TestValidateGraphCompositionRejectsMultipleDrivers(t *testing.T) {
	contract := validGraphCompositionContract()
	contract.ParentInputs = append(contract.ParentInputs, GraphCompositionPort{ID: "source-2", DataType: "record", Required: true})
	contract.Bindings = append(contract.Bindings,
		GraphCompositionBinding{FromPortID: "source-2", ToCapabilityID: "normalizer", ToPortID: "raw"},
	)
	result, err := ValidateGraphComposition(contract)
	if err != nil {
		t.Fatal(err)
	}
	if result.Value != per.ZyrionFalse || len(result.Violations) == 0 {
		t.Fatalf("multiple drivers were not rejected: %+v", result)
	}
}

func TestValidateGraphCompositionForProposalRejectsForeignChild(t *testing.T) {
	graph, need := graphDecompositionFixture(t)
	proposals, err := DiscoverGraphDecompositions(graph, need, per.RootCID("root:agent"), 4, GraphDecompositionOptions{MaxCandidates: 8})
	if err != nil || len(proposals) == 0 {
		t.Fatalf("discover proposals: count=%d err=%v", len(proposals), err)
	}
	proposal := proposals[0]
	contract := validGraphCompositionContract()
	contract.ParentCapabilityID = proposal.ProposedCapability.ID
	contract.Components[0].CapabilityID = proposal.Components[0].Capability.ID
	contract.Components[1].CapabilityID = proposal.Components[1].Capability.ID
	contract.Components[1].SourceRef = proposal.Components[0].AbstractionRef
	if _, err := ValidateGraphCompositionForProposal(proposal, contract); err == nil {
		t.Fatal("composition contract referencing a foreign child capability was accepted")
	}
}

func TestValidateGraphCompositionKeepsDisconnectedChildIndeterminate(t *testing.T) {
	contract := validGraphCompositionContract()
	contract.Components = append(contract.Components, GraphCompositionComponent{CapabilityID: "unused", Outputs: []GraphCompositionPort{{ID: "orphan", DataType: "record"}}})
	result, err := ValidateGraphComposition(contract)
	if err != nil {
		t.Fatal(err)
	}
	if result.Value != per.ZyrionIndeterminate || result.Complete || len(result.MissingBindings) == 0 {
		t.Fatalf("disconnected child was treated as part of a complete composition: %+v", result)
	}
}

func TestValidateGraphCompositionRejectsExcessiveBudgets(t *testing.T) {
	contract := validGraphCompositionContract()
	contract.Bindings = make([]GraphCompositionBinding, maxGraphCompositionBindings+1)
	if _, err := ValidateGraphComposition(contract); err == nil {
		t.Fatal("oversized composition binding budget was accepted")
	}
}

func TestGraphCompositionContractBuilderUsesImmutableSourceInterfaces(t *testing.T) {
	graph, need := graphDecompositionFixture(t)
	proposals, err := DiscoverGraphDecompositions(graph, need, per.RootCID("root:agent"), 4, GraphDecompositionOptions{MaxCandidates: 8})
	if err != nil || len(proposals) == 0 {
		t.Fatalf("discover proposals: count=%d err=%v", len(proposals), err)
	}
	proposal := proposals[0]
	firstID := proposal.Components[0].Capability.ID
	secondID := proposal.Components[1].Capability.ID
	contract, err := GraphCompositionContractFromProposal(
		proposal,
		[]GraphCompositionPort{{ID: "input", DataType: "record", Required: true}},
		[]GraphCompositionPort{{ID: "output", DataType: "record", Required: true}},
		[]GraphCompositionBinding{
			{FromPortID: "input", ToCapabilityID: firstID, ToPortID: "input"},
			{FromCapabilityID: firstID, FromPortID: "output", ToCapabilityID: secondID, ToPortID: "input"},
			{FromCapabilityID: secondID, FromPortID: "output", ToPortID: "output"},
		},
		nil, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(contract.Components) != 2 || contract.Components[0].SourceRef == (GraphObjectRef{}) {
		t.Fatalf("builder did not preserve exact source abstraction references: %+v", contract.Components)
	}
	if _, err := ValidateGraphCompositionForProposal(proposal, contract); err != nil {
		t.Fatalf("source-derived composition contract failed validation: %v", err)
	}
	contract.Components[0].Inputs[0].DataType = "spoofed-type"
	if _, err := ValidateGraphCompositionForProposal(proposal, contract); err == nil {
		t.Fatal("composition contract was allowed to rewrite an immutable source port schema")
	}
}

func TestGraphCompositionContractBuilderRejectsMissingTypedInterface(t *testing.T) {
	graph, need := graphDecompositionFixture(t)
	proposals, err := DiscoverGraphDecompositions(graph, need, per.RootCID("root:agent"), 4, GraphDecompositionOptions{MaxCandidates: 8})
	if err != nil || len(proposals) == 0 {
		t.Fatalf("discover proposals: count=%d err=%v", len(proposals), err)
	}
	proposal := proposals[0]
	proposal.Components[0].SourceAbstraction.CapabilityInterfaces = nil
	if _, err := GraphCompositionContractFromProposal(
		proposal, nil, []GraphCompositionPort{{ID: "output", DataType: "record", Required: true}}, nil, nil, nil,
	); err == nil {
		t.Fatal("source abstraction without typed interface was used for composition")
	}
}
