package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestMCPCompositionSpecializationExecutesUnseenFacts(t *testing.T) {
	input := `{"jsonrpc":"2.0","id":61,"method":"tools/call","params":{"name":"arkea.specialize_composition_and_reason","arguments":{"hypothesis":{"candidate":{"id":"induced-composition:owns+located-in->eligible-for","premises":[{"subject":"$x","predicate":"owns","object":"$y"},{"subject":"$y","predicate":"located-in","object":"$z"}],"conclusion":{"subject":"$x","predicate":"eligible-for","object":"$z"}},"status":"indeterminate","value":2,"support":2,"examples":[{"first":{"statement":{"subject":"a","predicate":"owns","object":"b"},"value":1,"evidence_cids":["e1"]},"second":{"statement":{"subject":"b","predicate":"located-in","object":"c"},"value":1,"evidence_cids":["e2"]},"conclusion":{"statement":{"subject":"a","predicate":"eligible-for","object":"c"},"value":1,"evidence_cids":["e3"]}},{"first":{"statement":{"subject":"d","predicate":"owns","object":"e"},"value":1,"evidence_cids":["e4"]},"second":{"statement":{"subject":"e","predicate":"located-in","object":"f"},"value":1,"evidence_cids":["e5"]},"conclusion":{"statement":{"subject":"d","predicate":"eligible-for","object":"f"},"value":1,"evidence_cids":["e6"]}}],"evidence_cids":["e1","e2","e3","e4","e5","e6"]},"source_capabilities":["recognize-ownership","resolve-location"],"specialization_options":{"minimum_support":2},"root_cid":"root:mcp-composition","version":4,"facts":[{"statement":{"subject":"u","predicate":"owns","object":"v"},"value":1},{"statement":{"subject":"v","predicate":"located-in","object":"w"},"value":1}],"reasoning_options":{"max_rounds":8,"max_derivations":128,"max_evaluations":1024}}}}`
	var output bytes.Buffer
	if err := NewServer().Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
		t.Fatal(err)
	}
	result := response["result"].(map[string]any)
	if result["isError"] != false {
		t.Fatalf("composition specialization failed: %+v", result)
	}
	structured := result["structuredContent"].(map[string]any)
	if structured["hypothesis_value"].(float64) != float64(per.ZyrionIndeterminate) {
		t.Fatalf("MCP promoted unvalidated hypothesis: %+v", structured)
	}
	reasoning := structured["reasoning_result"].(map[string]any)
	if reasoning["root_cid"] != "root:mcp-composition" || reasoning["observed_version"].(float64) != 4 {
		t.Fatalf("PER scope lost: %+v", reasoning)
	}
	found := false
	for _, raw := range reasoning["facts"].([]any) {
		fact := raw.(map[string]any)
		statement := fact["statement"].(map[string]any)
		if statement["subject"] == "u" && statement["predicate"] == "eligible-for" &&
			statement["object"] == "w" && fact["value"].(float64) == float64(per.ZyrionIndeterminate) {
			found = true
		}
	}
	if !found {
		t.Fatalf("specialized MCP engine did not infer an indeterminate new relation: %+v", reasoning)
	}
}
