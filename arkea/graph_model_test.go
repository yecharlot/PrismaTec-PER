package arkea

import (
	"encoding/json"
	"strings"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func graphTestObject(t *testing.T, id string, kind GraphObjectKind) GraphObject {
	t.Helper()
	object, err := NewGraphObject(per.RootCID("root-a"), id, kind, 1, json.RawMessage(`{"name":"`+id+`"}`), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return object
}

func graphTestRef(id string) GraphObjectRef {
	return GraphObjectRef{RootCID: per.RootCID("root-a"), ObjectID: id, Version: 1}
}

func TestIntellectualGraphValidatesNaryDerivationAndDisagreement(t *testing.T) {
	p1 := graphTestObject(t, "observation-1", GraphObjectObservation)
	p2 := graphTestObject(t, "observation-2", GraphObjectObservation)
	rule := graphTestObject(t, "rule-1", GraphObjectRule)
	hypothesis := graphTestObject(t, "hypothesis-1", GraphObjectHypothesis)
	truth, falsity := per.ZyrionTrue, per.ZyrionFalse

	graph := IntellectualGraph{
		SchemaVersion: GraphSchemaVersion,
		RootCID:       per.RootCID("root-a"),
		Objects:       []GraphObject{p1, p2, rule, hypothesis},
		Relations: []GraphRelation{
			{RootCID: per.RootCID("root-a"), ID: "support-1", Kind: GraphSupports, Version: 1, Source: graphTestRef(p1.ID), Target: graphTestRef(hypothesis.ID), Value: &truth},
			{RootCID: per.RootCID("root-a"), ID: "contradiction-1", Kind: GraphContradicts, Version: 1, Source: graphTestRef(p2.ID), Target: graphTestRef(hypothesis.ID), Value: &falsity},
		},
		Derivations: []GraphDerivation{{
			RootCID: per.RootCID("root-a"), ID: "derivation-1", Version: 1, Value: per.ZyrionIndeterminate,
			Participants: []DerivationParticipant{
				{Role: "premise", Ref: graphTestRef(p1.ID)},
				{Role: "premise", Ref: graphTestRef(p2.ID)},
				{Role: "rule", Ref: graphTestRef(rule.ID)},
			},
		}},
	}
	if err := graph.Validate(); err != nil {
		t.Fatalf("valid graph rejected: %v", err)
	}
}

func TestIntellectualGraphRejectsMissingLocalEndpoint(t *testing.T) {
	source := graphTestObject(t, "source", GraphObjectObservation)
	target := graphTestObject(t, "target", GraphObjectHypothesis)
	value := per.ZyrionIndeterminate
	graph := IntellectualGraph{
		SchemaVersion: GraphSchemaVersion, RootCID: per.RootCID("root-a"),
		Objects: []GraphObject{source, target},
		Relations: []GraphRelation{{
			RootCID: per.RootCID("root-a"), ID: "r1", Kind: GraphSupports, Version: 1,
			Source: graphTestRef("missing"), Target: graphTestRef(target.ID), Value: &value,
		}},
	}
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "unresolved local endpoint") {
		t.Fatalf("expected missing endpoint error, got %v", err)
	}
}

func TestIntellectualGraphRequiresExplicitExternalReference(t *testing.T) {
	source := graphTestObject(t, "source", GraphObjectObservation)
	value := per.ZyrionTrue
	graph := IntellectualGraph{
		SchemaVersion: GraphSchemaVersion, RootCID: per.RootCID("root-a"),
		Objects: []GraphObject{source},
		Relations: []GraphRelation{{
			RootCID: per.RootCID("root-a"), ID: "r1", Kind: GraphReferencesEvidence, Version: 1,
			Source: graphTestRef(source.ID),
			Target: GraphObjectRef{RootCID: per.RootCID("root-b"), ObjectID: "remote", Version: 2},
			Value:  &value,
		}},
	}
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "explicitly external") {
		t.Fatalf("expected explicit external reference error, got %v", err)
	}
	graph.Relations[0].Target.External = true
	if err := graph.Validate(); err != nil {
		t.Fatalf("explicit external ref rejected: %v", err)
	}
}

func TestIntellectualGraphPreservesNonPropositionalRelation(t *testing.T) {
	source := graphTestObject(t, "source", GraphObjectAbstraction)
	target := graphTestObject(t, "target", GraphObjectEngine)
	graph := IntellectualGraph{
		SchemaVersion: GraphSchemaVersion, RootCID: per.RootCID("root-a"),
		Objects: []GraphObject{source, target},
		Relations: []GraphRelation{{
			RootCID: per.RootCID("root-a"), ID: "r1", Kind: GraphRequiresCapability, Version: 1,
			Source: graphTestRef(source.ID), Target: graphTestRef(target.ID), NonPropositional: true,
		}},
	}
	if err := graph.Validate(); err != nil {
		t.Fatalf("non-propositional relation rejected: %v", err)
	}
	value := per.ZyrionIndeterminate
	graph.Relations[0].Value = &value
	if err := graph.Validate(); err == nil {
		t.Fatal("non-propositional relation accepted a truth value")
	}
}

func TestNewGraphObjectDigestIsOrderIndependentForSetFields(t *testing.T) {
	refA := GraphObjectRef{RootCID: per.RootCID("root-b"), ObjectID: "b", Version: 1, External: true}
	refB := GraphObjectRef{RootCID: per.RootCID("root-c"), ObjectID: "c", Version: 2, External: true}
	first, err := NewGraphObject(per.RootCID("root-a"), "object", GraphObjectHypothesis, 1, json.RawMessage(`{"x":1}`), []GraphObjectRef{refA, refB}, []string{"cid-b", "cid-a"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewGraphObject(per.RootCID("root-a"), "object", GraphObjectHypothesis, 1, json.RawMessage(`{"x":1}`), []GraphObjectRef{refB, refA}, []string{"cid-a", "cid-b"})
	if err != nil {
		t.Fatal(err)
	}
	if first.ContentDigest != second.ContentDigest {
		t.Fatalf("digest depends on set ordering: %s != %s", first.ContentDigest, second.ContentDigest)
	}
}

func TestIntellectualGraphDetectsContentTampering(t *testing.T) {
	object := graphTestObject(t, "hypothesis", GraphObjectHypothesis)
	object.Payload = json.RawMessage(`{"tampered":true}`)
	graph := IntellectualGraph{SchemaVersion: GraphSchemaVersion, RootCID: per.RootCID("root-a"), Objects: []GraphObject{object}}
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "content digest mismatch") {
		t.Fatalf("expected digest mismatch, got %v", err)
	}
}

func TestIntellectualGraphCanonicalJSONIgnoresCollectionOrder(t *testing.T) {
	a := graphTestObject(t, "a", GraphObjectObservation)
	b := graphTestObject(t, "b", GraphObjectHypothesis)
	graph1 := IntellectualGraph{SchemaVersion: GraphSchemaVersion, RootCID: per.RootCID("root-a"), Objects: []GraphObject{a, b}}
	graph2 := IntellectualGraph{SchemaVersion: GraphSchemaVersion, RootCID: per.RootCID("root-a"), Objects: []GraphObject{b, a}}
	first, err := graph1.CanonicalJSON()
	if err != nil {
		t.Fatal(err)
	}
	second, err := graph2.CanonicalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatalf("canonical graph differs by collection order:\n%s\n%s", first, second)
	}
}

func TestIntellectualGraphRejectsUnknownObjectKind(t *testing.T) {
	object, err := NewGraphObject(per.RootCID("root-a"), "unknown", GraphObjectKind("mystery"), 1, json.RawMessage(`{"x":1}`), nil, nil)
	if err == nil {
		t.Fatal("unknown object kind was accepted")
	}
	if object.ID != "" {
		t.Fatal("invalid object unexpectedly returned a value")
	}
}

func TestIntellectualGraphRejectsDuplicateEvidenceAndScope(t *testing.T) {
	_, err := NewGraphObject(per.RootCID("root-a"), "observation", GraphObjectObservation, 1, json.RawMessage(`{"x":1}`), nil, []string{"cid-a", "cid-a"})
	if err == nil {
		t.Fatal("duplicate evidence reference was accepted")
	}
	source := graphTestObject(t, "source", GraphObjectObservation)
	target := graphTestObject(t, "target", GraphObjectHypothesis)
	value := per.ZyrionTrue
	graph := IntellectualGraph{
		SchemaVersion: GraphSchemaVersion, RootCID: per.RootCID("root-a"),
		Objects: []GraphObject{source, target},
		Relations: []GraphRelation{{
			RootCID: per.RootCID("root-a"), ID: "r1", Kind: GraphSupports, Version: 1,
			Source: graphTestRef(source.ID), Target: graphTestRef(target.ID), Value: &value,
			Scope: []string{"domain-a", "domain-a"},
		}},
	}
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "duplicate relation scope") {
		t.Fatalf("expected duplicate scope rejection, got %v", err)
	}
}

func TestIntellectualGraphRejectsDerivationRoleKindMismatch(t *testing.T) {
	p1 := graphTestObject(t, "premise-1", GraphObjectObservation)
	p2 := graphTestObject(t, "premise-2", GraphObjectObservation)
	notRule := graphTestObject(t, "not-a-rule", GraphObjectHypothesis)
	graph := IntellectualGraph{
		SchemaVersion: GraphSchemaVersion, RootCID: per.RootCID("root-a"),
		Objects: []GraphObject{p1, p2, notRule},
		Derivations: []GraphDerivation{{
			RootCID: per.RootCID("root-a"), ID: "d1", Version: 1, Value: per.ZyrionTrue,
			Participants: []DerivationParticipant{
				{Role: "premise", Ref: graphTestRef(p1.ID)},
				{Role: "premise", Ref: graphTestRef(p2.ID)},
				{Role: "rule", Ref: graphTestRef(notRule.ID)},
			},
		}},
	}
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "not a rule") {
		t.Fatalf("expected typed rule rejection, got %v", err)
	}
}

func TestIntellectualGraphKeepsKindStableAcrossVersions(t *testing.T) {
	v1 := graphTestObject(t, "stable-id", GraphObjectHypothesis)
	v2, err := NewGraphObject(per.RootCID("root-a"), "stable-id", GraphObjectRule, 2, json.RawMessage(`{"version":2}`), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	graph := IntellectualGraph{
		SchemaVersion: GraphSchemaVersion, RootCID: per.RootCID("root-a"),
		Objects: []GraphObject{v1, v2},
	}
	if err := graph.Validate(); err == nil || !strings.Contains(err.Error(), "changed kind") {
		t.Fatalf("expected logical kind change rejection, got %v", err)
	}
}


func TestIntellectualGraphValidatesRelationEndpointSemantics(t *testing.T) {
	tests := []struct {
		name       string
		kind       GraphRelationKind
		sourceKind GraphObjectKind
		targetKind GraphObjectKind
	}{
		{"uses rule", GraphUsesRule, GraphObjectDerivation, GraphObjectRule},
		{"executes engine", GraphExecutedByEngine, GraphObjectDerivation, GraphObjectEngine},
		{"tests hypothesis", GraphTestsHypothesis, GraphObjectInquiry, GraphObjectHypothesis},
		{"answers inquiry", GraphAnswersInquiry, GraphObjectObservation, GraphObjectInquiry},
		{"assessed by", GraphAssessedBy, GraphObjectCandidate, GraphObjectValidation},
		{"references evidence", GraphReferencesEvidence, GraphObjectObservation, GraphObjectEvidence},
		{"belongs to abstraction", GraphBelongsToAbstraction, GraphObjectCandidate, GraphObjectAbstraction},
		{"observed in", GraphObservedIn, GraphObjectObservation, GraphObjectExperiment},
		{"composed from", GraphComposedFrom, GraphObjectCandidate, GraphObjectAbstraction},
		{"generated in response", GraphGeneratedInResponse, GraphObjectHypothesis, GraphObjectInquiry},
		{"committed by", GraphCommittedBy, GraphObjectCandidate, GraphObjectDecision},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := graphTestObject(t, "source", tt.sourceKind)
			target := graphTestObject(t, "target", tt.targetKind)
			value := per.ZyrionTrue
			graph := IntellectualGraph{
				SchemaVersion: GraphSchemaVersion, RootCID: per.RootCID("root-a"),
				Objects: []GraphObject{source, target},
				Relations: []GraphRelation{{
					RootCID: per.RootCID("root-a"), ID: "relation", Kind: tt.kind, Version: 1,
					Source: graphTestRef(source.ID), Target: graphTestRef(target.ID), Value: &value,
				}},
			}
			if err := graph.Validate(); err != nil {
				t.Fatalf("valid endpoint types rejected: %v", err)
			}
		})
	}
}

func TestIntellectualGraphRejectsInvalidRelationDirectionAndKinds(t *testing.T) {
	tests := []struct {
		name       string
		kind       GraphRelationKind
		sourceKind GraphObjectKind
		targetKind GraphObjectKind
	}{
		{"uses-rule wrong source", GraphUsesRule, GraphObjectObservation, GraphObjectRule},
		{"engine relation reversed", GraphExecutedByEngine, GraphObjectEngine, GraphObjectDerivation},
		{"tests hypothesis wrong target", GraphTestsHypothesis, GraphObjectInquiry, GraphObjectRule},
		{"answers inquiry reversed", GraphAnswersInquiry, GraphObjectInquiry, GraphObjectObservation},
		{"evidence wrong target", GraphReferencesEvidence, GraphObjectObservation, GraphObjectHypothesis},
		{"abstraction wrong target", GraphBelongsToAbstraction, GraphObjectCandidate, GraphObjectEngine},
		{"composed-from wrong source", GraphComposedFrom, GraphObjectAbstraction, GraphObjectCandidate},
		{"committed-by wrong target", GraphCommittedBy, GraphObjectCandidate, GraphObjectValidation},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := graphTestObject(t, "source", tt.sourceKind)
			target := graphTestObject(t, "target", tt.targetKind)
			value := per.ZyrionTrue
			graph := IntellectualGraph{
				SchemaVersion: GraphSchemaVersion, RootCID: per.RootCID("root-a"),
				Objects: []GraphObject{source, target},
				Relations: []GraphRelation{{
					RootCID: per.RootCID("root-a"), ID: "relation", Kind: tt.kind, Version: 1,
					Source: graphTestRef(source.ID), Target: graphTestRef(target.ID), Value: &value,
				}},
			}
			if err := graph.Validate(); err == nil {
				t.Fatal("invalid relation endpoint semantics were accepted")
			}
		})
	}
}

func TestIntellectualGraphSupersedesRequiresNewerVersionOfSameObject(t *testing.T) {
	older := graphTestObject(t, "hypothesis", GraphObjectHypothesis)
	newer, err := NewGraphObject(per.RootCID("root-a"), "hypothesis", GraphObjectHypothesis, 2, json.RawMessage(`{"version":2}`), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	value := per.ZyrionTrue
	graph := IntellectualGraph{
		SchemaVersion: GraphSchemaVersion, RootCID: per.RootCID("root-a"),
		Objects: []GraphObject{older, newer},
		Relations: []GraphRelation{{
			RootCID: per.RootCID("root-a"), ID: "supersedes", Kind: GraphSupersedes, Version: 1,
			Source: graphTestRef("hypothesis"), Target: graphTestRef("hypothesis"), Value: &value,
		}},
	}
	graph.Relations[0].Source.Version = 2
	if err := graph.Validate(); err != nil {
		t.Fatalf("newer version should supersede older version: %v", err)
	}
	graph.Relations[0].Source.Version = 1
	if err := graph.Validate(); err == nil {
		t.Fatal("same-version supersession was accepted")
	}
}
