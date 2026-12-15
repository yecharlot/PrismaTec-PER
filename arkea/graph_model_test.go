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
