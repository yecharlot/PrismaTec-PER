package per

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestCompileLISPAIAOSPreservesOriginalFlowAndOrgeDeclarations(t *testing.T) {
	source := `
; Original AlsetOS declarative surface, reduced to the supported core.
(flow warehouse
  (version "2.1.0")
  (desc "Inventory control flow")
  (orge worker
    (kind service)
    (desc "Inventory worker")
    (cap inventory.read inventory.write)
    (goal "keep stock consistent")
    (requires inventory.v1 "1.0")
    (state (status "ready") (active true) (nullable null) (count 3))
    (rule stock-positive
      (when (gt stock 0) (exists sku))
      (then status "available")
      (indeterminate "review"))
  )
  (orge inventory
    (kind service)
    (provides inventory.v1 "1.0")
  )
  (bind worker inventory inventory.v1 "1.0")
  (assemble worker inventory)
  (test initial-status (eq status "ready"))
  (test has-stock (exists stock))
  (deploy web (devices mobile tablet desktop) (out "./dist"))
  (gene (mode bounded))
  (mind (profile ternary))
  (pulse (topic entity.committed))
)
(orge dashboard
  (kind ui)
  (ui
    (column
      (label "Inventory")
      (button "Refresh" (emit inventory.refresh) (bind inventory.status)
        (props (radius "8px") (padding "12px")))
      (image (src "asset://inventory"))
    )
  )
)
`
	manifest, err := CompileLISPAIAOS(source, RootCID("root:warehouse"))
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Name != "warehouse" || manifest.Version != "2.1.0" || manifest.Description != "Inventory control flow" {
		t.Fatalf("unexpected flow header: %+v", manifest)
	}
	if len(manifest.Organisms) != 3 || len(manifest.Binds) != 1 || len(manifest.Assemble) != 2 || len(manifest.Tests) != 2 {
		t.Fatalf("unexpected compiled declaration counts: organisms=%d binds=%d assemble=%d tests=%d",
			len(manifest.Organisms), len(manifest.Binds), len(manifest.Assemble), len(manifest.Tests))
	}
	worker := manifest.Organisms[2]
	if worker.Name != "dashboard" {
		worker = manifest.Organisms[0]
	}
	if worker.Name != "worker" || len(worker.Rules) != 1 || len(worker.Rules[0].When) != 2 {
		t.Fatalf("worker rules not compiled: %+v", worker)
	}
	if string(worker.Rules[0].ThenOnIndeterminate) != `"review"` {
		t.Fatalf("indeterminate branch lost: %s", worker.Rules[0].ThenOnIndeterminate)
	}
	if string(worker.InitialState["nullable"]) != "null" || string(worker.InitialState["active"]) != "true" {
		t.Fatalf("typed initial state not preserved: %+v", worker.InitialState)
	}
	if manifest.SurfaceOID != "alset:org:dashboard:1" {
		t.Fatalf("unexpected active surface: %s", manifest.SurfaceOID)
	}
	button := manifest.Surfaces[manifest.SurfaceOID].Kids[1]
	if button.Type != "button" || button.Text != "Refresh" || button.Emit != "inventory.refresh" ||
		button.Bind != "inventory.status" || button.Props["radius"] != "8px" {
		t.Fatalf("UI declaration was not preserved: %+v", button)
	}
	if manifest.Meta["legacy.gene"] == "" || manifest.Meta["legacy.mind"] == "" || manifest.Meta["legacy.pulse"] == "" {
		t.Fatalf("legacy flow directives not retained in metadata: %+v", manifest.Meta)
	}
	if err := manifest.Validate(); err != nil {
		t.Fatal(err)
	}
	if _, err := manifest.DefinitionCID(); err != nil {
		t.Fatal(err)
	}
}

func TestCompileLISPAIAOSRejectsUnknownAndMalformedForms(t *testing.T) {
	tests := []struct {
		name string
		source string
	}{
		{"missing-flow", "(orge worker (kind service))"},
		{"missing-orge", "(flow empty (version 1.0))"},
		{"unknown-top-level", "(flow x (orge a)) (mystery x)"},
		{"unknown-flow-directive", "(flow x (orge a) (execute shell))"},
		{"unknown-orge-directive", "(flow x (orge a (grant admin)))"},
		{"unknown-rule-clause", "(flow x (orge a (rule r (then status ready) (eval x))))"},
		{"invalid-contract-role-by-form", "(flow x (orge a (provides api 1.0)) (orge b (requires api 1.0)) (bind a b api 1.0))"},
		{"unclosed-list", "(flow x (orge a)"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := CompileLISPAIAOS(test.source, RootCID("root:test"))
			if err == nil {
				t.Fatal("expected malformed or unsupported AOS source to fail")
			}
		})
	}
}

func TestCompileLISPAIAOSRequiresRootCIDAndDoesNotGrantAuthority(t *testing.T) {
	source := "(flow sample (orge worker (cap filesystem.read network.connect)))"
	if _, err := CompileLISPAIAOS(source, RootCID("")); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("missing RootCID error = %v", err)
	}
	manifest, err := CompileLISPAIAOS(source, RootCID("root:sample"))
	if err != nil {
		t.Fatal(err)
	}
	var encoded map[string]any
	if err := json.Unmarshal(mustCanonicalAOS(t, manifest), &encoded); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(mustCanonicalAOS(t, manifest)), "Authority") {
		t.Fatal("AOS declaration unexpectedly serialized runtime authority")
	}
	if got := manifest.Organisms[0].Capabilities; len(got) != 2 || got[0] != "filesystem.read" || got[1] != "network.connect" {
		t.Fatalf("capability declarations not preserved as descriptive data: %v", got)
	}
}

func mustCanonicalAOS(t *testing.T, manifest AOSManifest) []byte {
	t.Helper()
	encoded, err := manifest.CanonicalBytes()
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}
