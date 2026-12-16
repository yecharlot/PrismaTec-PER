package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestInterpretToolObservationPreservesIndeterminacyAndProvenance(t *testing.T) {
	observation := ToolObservation{
		InvocationID: "invocation-17",
		ServerID:     "inventory",
		ServerName:   "inventory-service",
		ToolName:     "lookup",
		Content:      json.RawMessage("[{\"type\":\"text\",\"text\":\"The device is a sensor.\"}]"),
		Structured:   json.RawMessage("{\"device_id\":\"d-17\"}"),
	}
	interpreted, err := InterpretToolObservation(observation, "en")
	if err != nil {
		t.Fatal(err)
	}
	if !interpreted.Complete || len(interpreted.Assertions) != 1 {
		t.Fatalf("unexpected interpretation: %+v", interpreted)
	}
	assertion := interpreted.Assertions[0]
	if assertion.Subject != "The device" || assertion.Predicate != "is-a" ||
		assertion.Object != "sensor" || assertion.Value != per.ZyrionIndeterminate {
		t.Fatalf("unexpected semantic assertion: %+v", assertion)
	}
	if interpreted.InvocationID != observation.InvocationID || interpreted.ServerID != observation.ServerID ||
		interpreted.ServerName != observation.ServerName || interpreted.ToolName != observation.ToolName {
		t.Fatalf("source provenance was not preserved: %+v", interpreted)
	}
	facts, err := interpreted.Facts()
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 1 || facts[0].Value != per.ZyrionIndeterminate ||
		len(facts[0].EvidenceCIDs) != 0 {
		t.Fatalf("external text must become indeterminate facts without invented evidence CIDs: %+v", facts)
	}
}

func TestInterpretToolObservationRetainsUnresolvedText(t *testing.T) {
	observation := ToolObservation{
		InvocationID: "invocation-18", ServerID: "docs", ServerName: "documentation", ToolName: "search",
		Content: json.RawMessage("[{\"type\":\"text\",\"text\":\"The component is a controller.\"},{\"type\":\"text\",\"text\":\"Safety depends on load.\"},{\"type\":\"image\",\"data\":\"ignored\"}]"),
	}
	interpreted, err := InterpretToolObservation(observation, "en")
	if err != nil {
		t.Fatal(err)
	}
	if interpreted.Complete || len(interpreted.Assertions) != 1 || len(interpreted.Unresolved) != 1 {
		t.Fatalf("unsupported language must remain unresolved: %+v", interpreted)
	}
	if !strings.Contains(interpreted.Unresolved[0], "depends") {
		t.Fatalf("expected unresolved clause to be retained: %+v", interpreted.Unresolved)
	}
}

func TestInterpretToolObservationRejectsErrorsAndNonTextResults(t *testing.T) {
	base := ToolObservation{
		InvocationID: "invocation-19", ServerID: "remote", ServerName: "remote", ToolName: "query",
		Content: json.RawMessage("[{\"type\":\"image\",\"data\":\"opaque\"}]"),
	}
	if _, err := InterpretToolObservation(base, "en"); err == nil {
		t.Fatal("expected non-text result to be rejected")
	}
	base.IsError = true
	if _, err := InterpretToolObservation(base, "en"); err == nil {
		t.Fatal("expected tool error to be rejected")
	}
	base.IsError = false
	base.Content = json.RawMessage("{\"not\":\"an array\"}")
	if _, err := InterpretToolObservation(base, "en"); err == nil {
		t.Fatal("expected malformed content shape to be rejected")
	}
	base.Content = json.RawMessage("[{\"type\":\"text\",\"text\":\"The item is a component.\"}]")
	base.ServerID = ""
	if _, err := InterpretToolObservation(base, "en"); err == nil {
		t.Fatal("expected incomplete provenance to be rejected")
	}
}

func TestInterpretToolObservationEnforcesTextLimit(t *testing.T) {
	blocks := []map[string]string{{"type": "text", "text": strings.Repeat("x", maxToolInterpretationBytes+1)}}
	content, err := json.Marshal(blocks)
	if err != nil {
		t.Fatal(err)
	}
	observation := ToolObservation{
		InvocationID: "invocation-20", ServerID: "remote", ServerName: "remote", ToolName: "query",
		Content: content,
	}
	if _, err := InterpretToolObservation(observation, "en"); err == nil {
		t.Fatal("expected oversized text to fail")
	}
}

func TestToolInterpretationDoesNotFlattenNegativeClaims(t *testing.T) {
	observation := ToolObservation{
		InvocationID: "invocation-21", ServerID: "remote", ServerName: "remote", ToolName: "query",
		Content: json.RawMessage("[{\"type\":\"text\",\"text\":\"The device is not a sensor.\"}]"),
	}
	interpreted, err := InterpretToolObservation(observation, "en")
	if err != nil {
		t.Fatal(err)
	}
	if len(interpreted.Assertions) != 1 || interpreted.Assertions[0].Polarity != "negative" {
		t.Fatalf("expected negative semantic polarity to be preserved: %+v", interpreted.Assertions)
	}
	if _, err := interpreted.Facts(); err == nil {
		t.Fatal("negative claim must not be flattened into an ordinary reasoning fact")
	}
}
