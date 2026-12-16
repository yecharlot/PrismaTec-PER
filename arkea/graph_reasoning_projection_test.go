package arkea

import (
	"encoding/json"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestReasoningFactsFromGraphProjectsLatestEvidenceBoundObservations(t *testing.T) {
	root := per.RootCID("agent:projection-test")
	evidence, err := NewGraphObject(root, "evidence:one", GraphObjectEvidence, 1, json.RawMessage(`{"source":"test"}`), nil, []string{"cid:observation-v1", "cid:observation-v2"})
	if err != nil {
		t.Fatal(err)
	}
	firstPayload, _ := json.Marshal(GraphReasoningObservation{
		Statement: Statement{Subject: "signal", Predicate: "state", Object: "weak"},
		Value: per.ZyrionIndeterminate, SourceID: "sensor-a",
	})
	secondPayload, _ := json.Marshal(GraphReasoningObservation{
		Statement: Statement{Subject: "signal", Predicate: "state", Object: "weak"},
		Value: per.ZyrionTrue, SourceID: "sensor-b",
	})
	first, err := NewGraphObject(root, "observation:signal", GraphObjectObservation, 1, firstPayload, nil, []string{"cid:observation-v1"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewGraphObject(root, "observation:signal", GraphObjectObservation, 2, secondPayload, nil, []string{"cid:observation-v2"})
	if err != nil {
		t.Fatal(err)
	}
	graph := IntellectualGraph{
		SchemaVersion: GraphSchemaVersion, RootCID: root,
		Objects: []GraphObject{evidence, first, second},
	}
	facts, err := ReasoningFactsFromGraph(graph)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 1 || facts[0].Value != per.ZyrionTrue || len(facts[0].EvidenceCIDs) != 1 || facts[0].EvidenceCIDs[0] != "cid:observation-v2" {
		t.Fatalf("projection did not select the latest committed observation: %+v", facts)
	}
}

func TestReasoningFactsFromGraphDoesNotTurnMissingObservationIntoFalse(t *testing.T) {
	graph := IntellectualGraph{SchemaVersion: GraphSchemaVersion, RootCID: "agent:empty"}
	facts, err := ReasoningFactsFromGraph(graph)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 0 {
		t.Fatalf("empty graph produced facts: %+v", facts)
	}
}

func TestReasoningFactsFromGraphRejectsUnrepresentedEvidence(t *testing.T) {
	root := per.RootCID("agent:projection-invalid")
	payload, _ := json.Marshal(GraphReasoningObservation{
		Statement: Statement{Subject: "relay", Predicate: "state", Object: "offline"},
		Value: per.ZyrionTrue, SourceID: "agent-scout",
	})
	observation, err := NewGraphObject(root, "observation:relay", GraphObjectObservation, 1, payload, nil, []string{"cid:missing"})
	if err != nil {
		t.Fatal(err)
	}
	graph := IntellectualGraph{SchemaVersion: GraphSchemaVersion, RootCID: root, Objects: []GraphObject{observation}}
	if _, err := ReasoningFactsFromGraph(graph); err == nil {
		t.Fatal("projection accepted evidence not represented by a graph evidence object")
	}
}
