package nodeadmin

import (
	"context"
	"strings"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestEvaluateLispReturnsUncommittedProposal(t *testing.T) {
	result, err := evaluateLisp(context.Background(), `(recordar "feature.flag" "enabled")`)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Proposals) != 1 {
		t.Fatalf("proposals=%d, want 1", len(result.Proposals))
	}
	if result.Proposals[0].Key != "feature.flag" || result.Proposals[0].Value != `"enabled"` {
		t.Fatalf("unexpected proposal: %#v", result.Proposals[0])
	}
	if result.Value != `"enabled"` {
		t.Fatalf("value=%q, want enabled", result.Value)
	}
}

func TestEvaluateLispRejectsUnknownHostExecutionForms(t *testing.T) {
	if _, err := evaluateLisp(context.Background(), `(shell "id")`); err == nil {
		t.Fatal("unknown host-execution form unexpectedly accepted")
	}
	if _, err := per.ParseLispValue(strings.Repeat("(", 200), per.DefaultLispParseOptions()); err == nil {
		t.Fatal("malformed nested source unexpectedly parsed")
	}
}

func TestDashboardIncludesReadOnlyARKEAGraphExplorer(t *testing.T) {
	for _, required := range []string{
		`id="arkea-graph"`,
		`id="arkea-object-detail"`,
		`id="arkea-authority"`,
		`id="arkea-events"`,
		`Historial verificable del grafo`,
		`function renderARKEAGraphEvents(events,total,truncated)`,
		`graph_event_count:x.graph_event_count`,
		`Identidad y autoridad del organismo`,
		`authority_verification:x.authority_verification`,
		`function renderARKEAGraph(graph)`,
		`async function inspectARKEAGraph()`,
		`id="computational-model-graph"`,
		`id="computational-model-select"`,
		`id="computational-model-inputs"`,
		`id="computational-model-inference"`,
		`function evaluateSelectedComputationalModel()`,
		`function renderComputationalModel(object)`,
		`function showSelectedComputationalModel()`,
		"Explorador visual de solo lectura",
	} {
		if !strings.Contains(dashboardHTML, required) {
			t.Errorf("dashboard is missing ARKEA graph explorer element %q", required)
		}
	}
}
