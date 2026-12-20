package arkea

import (
	"context"
	"encoding/json"
	"path/filepath"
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
		Value:     per.ZyrionIndeterminate, SourceID: "sensor-a",
	})
	secondPayload, _ := json.Marshal(GraphReasoningObservation{
		Statement: Statement{Subject: "signal", Predicate: "state", Object: "weak"},
		Value:     per.ZyrionTrue, SourceID: "sensor-b",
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
		Value:     per.ZyrionTrue, SourceID: "agent-scout",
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

func TestReasoningFactsFromGraphWithEvidenceVerifiesContentBytes(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "blocks"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	root := per.RootCID("agent:evidence-verified")
	evidencePayload := GraphReasoningEvidence{
		ObservationID: "observation-7", SourceID: "scout-7",
		Statement: Statement{Subject: "network", Predicate: "signal", Object: "weak"},
		Value:     per.ZyrionTrue, Description: "synthetic observation",
	}
	block, err := json.Marshal(evidencePayload)
	if err != nil {
		t.Fatal(err)
	}
	cid, err := store.PutBlock(ctx, block)
	if err != nil {
		t.Fatal(err)
	}
	reference, _ := json.Marshal(GraphEvidenceReference{ObservationID: evidencePayload.ObservationID, SourceID: evidencePayload.SourceID, ContentCID: cid})
	evidence, err := NewGraphObject(root, "evidence:7", GraphObjectEvidence, 1, reference, nil, []string{cid})
	if err != nil {
		t.Fatal(err)
	}
	observationPayload, _ := json.Marshal(GraphReasoningObservation{
		ObservationID: evidencePayload.ObservationID, SourceID: evidencePayload.SourceID,
		Statement: evidencePayload.Statement, Value: evidencePayload.Value,
	})
	observation, err := NewGraphObject(root, "observation:7", GraphObjectObservation, 1, observationPayload, nil, []string{cid})
	if err != nil {
		t.Fatal(err)
	}
	graph := IntellectualGraph{SchemaVersion: GraphSchemaVersion, RootCID: root, Objects: []GraphObject{evidence, observation}}
	facts, err := ReasoningFactsFromGraphWithEvidence(ctx, graph, store)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 1 || facts[0].Value != per.ZyrionTrue {
		t.Fatalf("unexpected verified facts: %+v", facts)
	}

	tamperedPayload, _ := json.Marshal(GraphReasoningObservation{
		ObservationID: evidencePayload.ObservationID, SourceID: evidencePayload.SourceID,
		Statement: evidencePayload.Statement, Value: per.ZyrionFalse,
	})
	tampered, err := NewGraphObject(root, "observation:7", GraphObjectObservation, 2, tamperedPayload, nil, []string{cid})
	if err != nil {
		t.Fatal(err)
	}
	graph.Objects = append(graph.Objects, tampered)
	if _, err := ReasoningFactsFromGraphWithEvidence(ctx, graph, store); err == nil {
		t.Fatal("projection accepted a graph claim that disagrees with the CID-addressed evidence bytes")
	}
}
