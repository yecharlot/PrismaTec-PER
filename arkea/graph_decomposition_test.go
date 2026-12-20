package arkea

import (
	"encoding/json"
	"strings"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func graphAbstractionObject(t *testing.T, graphRoot per.RootCID, id string, sourceRoot per.RootCID, version uint64, capability Capability) GraphObject {
	t.Helper()
	abstraction := Abstraction{
		SchemaVersion: AbstractionSchemaVersion,
		RootCID:       sourceRoot, EntityVersion: version, Label: id,
		Capabilities: []Capability{capability},
		CapabilityInterfaces: []CapabilityInterface{{
			CapabilityID: capability.ID,
			Inputs:       []CapabilityPort{{ID: "input", DataType: "record", Required: true}},
			Outputs:      []CapabilityPort{{ID: "output", DataType: "record"}},
		}},
	}
	payload, err := json.Marshal(abstraction)
	if err != nil {
		t.Fatal(err)
	}
	object, err := NewGraphObject(graphRoot, id, GraphObjectAbstraction, 1, payload, nil, []string{"evidence:" + id})
	if err != nil {
		t.Fatal(err)
	}
	return object
}

func graphDecompositionFixture(t *testing.T) (IntellectualGraph, IntellectualNeed) {
	t.Helper()
	graphRoot := per.RootCID("root:arkea-knowledge")
	first := graphAbstractionObject(t, graphRoot, "relation-recognizer", "root:source-a", 3, Capability{
		ID: "recognize-relations", Description: "recognizes relation links between inventory transitions",
		Contract: "returns normalized relation descriptors",
	})
	second := graphAbstractionObject(t, graphRoot, "condition-evaluator", "root:source-b", 7, Capability{
		ID: "evaluate-conditions", Description: "evaluates conditions for inventory transitions",
		Contract: "returns ternary condition results",
	})
	third := graphAbstractionObject(t, graphRoot, "inventory-auditor", "root:source-c", 2, Capability{
		ID: "audit-transitions", Description: "audits inventory transitions",
		Contract: "returns audit records for transitions",
	})
	fourth := graphAbstractionObject(t, graphRoot, "condition-relation-auditor", "root:source-d", 5, Capability{
		ID: "audit-condition-relations", Description: "evaluates relation conditions for inventory transitions",
		Contract: "returns relation and condition audit records",
	})
	graph := IntellectualGraph{
		SchemaVersion: GraphSchemaVersion, RootCID: graphRoot,
		Objects: []GraphObject{first, second, third, fourth},
	}
	need := IntellectualNeed{
		ID:                   "inventory-condition-analysis",
		Problem:              "system cannot evaluate relation links and conditions for inventory transitions",
		RequiredOutcome:      "produce a conditional relation assessment for inventory transitions",
		RequiredCapabilityID: "conditional-relation-assessment",
		Context:              "inventory audit",
		EvidenceCIDs:         []string{"evidence:observed-gap"},
	}
	return graph, need
}

func TestDiscoverGraphDecompositionsFindsEvidenceBackedCapabilityPair(t *testing.T) {
	graph, need := graphDecompositionFixture(t)
	proposals, err := DiscoverGraphDecompositions(graph, need, per.RootCID("root:agent"), 4, GraphDecompositionOptions{MaxCandidates: 8})
	if err != nil {
		t.Fatal(err)
	}
	if len(proposals) < 1 {
		t.Fatalf("expected one pair proposal, got %d: %+v", len(proposals), proposals)
	}
	proposal := proposals[0]
	if proposal.NeedID != need.ID || proposal.ParentRootCID != "root:agent" || proposal.ParentVersion != 4 {
		t.Fatalf("proposal lost parent snapshot: %+v", proposal)
	}
	if len(proposal.Components) != 2 || len(proposal.ChildNeeds) != 2 || !proposal.RequiresAssessment {
		t.Fatalf("proposal is incomplete: %+v", proposal)
	}
	if proposal.Components[0].AbstractionRef.ObjectID == proposal.Components[1].AbstractionRef.ObjectID {
		t.Fatal("expected two distinct graph abstractions")
	}
	if len(proposal.Components[0].EvidenceCIDs) == 0 || len(proposal.Components[1].EvidenceCIDs) == 0 {
		t.Fatal("graph-backed components lost their evidence references")
	}
	if len(proposal.UncoveredTerms) == 0 {
		t.Fatal("expected uncovered terms to remain explicit rather than being silently treated as solved")
	}
}

func TestGraphProposalBuildsCandidateRequestButDoesNotInventValidation(t *testing.T) {
	graph, need := graphDecompositionFixture(t)
	proposals, err := DiscoverGraphDecompositions(graph, need, per.RootCID("root:agent"), 4, GraphDecompositionOptions{MaxCandidates: 8})
	if err != nil || len(proposals) < 1 {
		t.Fatalf("discover proposals: count=%d err=%v", len(proposals), err)
	}
	request, err := BuildCandidateRequest(proposals[0], nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if request.Need.ID != need.ID || len(request.Sources) != 2 || len(request.SourceAbstractions) != 2 {
		t.Fatalf("candidate request lost graph sources: %+v", request)
	}
	if len(request.NeedAssessments) != 0 || len(request.CandidateAssessments) != 0 {
		t.Fatal("graph discovery invented validation assessments")
	}
	if _, err := GenerateCandidate(request); err == nil {
		t.Fatal("candidate generator accepted graph proposal without independent assessments")
	}

	request, err = BuildCandidateRequest(
		proposals[0],
		generatorAssessments(per.ZyrionTrue, per.ZyrionFalse, per.ZyrionTrue),
		generatorAssessments(per.ZyrionTrue, per.ZyrionTrue, per.ZyrionTrue),
	)
	if err != nil {
		t.Fatal(err)
	}
	request.NeedAssessments[1].Failure = FailureStructuralInsufficiency
	candidate, err := GenerateCandidate(request)
	if err != nil {
		t.Fatal(err)
	}
	if !candidate.Eligible || candidate.Need.RequiredCapabilityID != need.RequiredCapabilityID {
		t.Fatalf("validated graph-derived candidate was not generated: %+v", candidate)
	}
}

func TestDiscoverGraphDecompositionsRejectsUnboundedAndInvalidInputs(t *testing.T) {
	graph, need := graphDecompositionFixture(t)
	if _, err := DiscoverGraphDecompositions(graph, need, "root:agent", 1, GraphDecompositionOptions{MaxCandidates: maxGraphDecompositionCandidates + 1}); err == nil {
		t.Fatal("oversized candidate budget was accepted")
	}
	if _, err := DiscoverGraphDecompositions(graph, need, "", 1, GraphDecompositionOptions{MaxCandidates: 1}); err == nil {
		t.Fatal("missing parent RootCID was accepted")
	}
	need.EvidenceCIDs = nil
	if _, err := DiscoverGraphDecompositions(graph, need, "root:agent", 1, GraphDecompositionOptions{MaxCandidates: 1}); err == nil {
		t.Fatal("need without evidence was accepted")
	}
}

func TestDiscoverGraphDecompositionsSkipsAbstractionsWithoutEvidence(t *testing.T) {
	graph, need := graphDecompositionFixture(t)
	for i := range graph.Objects {
		graph.Objects[i].EvidenceCIDs = nil
		graph.Objects[i], _ = NewGraphObject(graph.RootCID, graph.Objects[i].ID, GraphObjectAbstraction, graph.Objects[i].Version, graph.Objects[i].Payload, nil, nil)
	}
	proposals, err := DiscoverGraphDecompositions(graph, need, "root:agent", 1, GraphDecompositionOptions{MaxCandidates: 4})
	if err != nil {
		t.Fatal(err)
	}
	if len(proposals) != 0 {
		t.Fatalf("unreferenced abstractions were used: %+v", proposals)
	}
}

func TestDiscoverGraphDecompositionsRejectsMalformedAbstractionPayload(t *testing.T) {
	graph, need := graphDecompositionFixture(t)
	graph.Objects[0], _ = NewGraphObject(graph.RootCID, "malformed", GraphObjectAbstraction, 1, json.RawMessage(`{"not_an_abstraction":true}`), nil, []string{"evidence:malformed"})
	if _, err := DiscoverGraphDecompositions(graph, need, "root:agent", 1, GraphDecompositionOptions{MaxCandidates: 4}); err == nil || !strings.Contains(err.Error(), "invalid abstraction object") {
		t.Fatalf("expected malformed abstraction error, got %v", err)
	}
}
