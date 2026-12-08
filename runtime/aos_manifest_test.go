package per

import (
	"encoding/json"
	"errors"
	"testing"
)

func validAOSManifestFixture() AOSManifest {
	return AOSManifest{
		SchemaVersion: AOSManifestSchemaVersion,
		RootCID:       "root:organism-1",
		Platform:      "AlsetOS",
		Name:          "warehouse-flow",
		Version:       "1.0.0",
		Source:        "lispai-aos",
		SurfaceOID:    "alset:org:dashboard:1",
		Organisms: []AOSOrganismDecl{
			{
				OID:          "alset:org:worker:1",
				Name:         "worker",
				Version:      "1.0.0",
				Kind:         "WORKER",
				Capabilities: []string{"inventory.read", "inventory.write"},
				Goals:        []string{"keep inventory consistent"},
				Contracts:    []AOSContractRef{{Name: "inventory.v1", Version: "1.0", Role: "requires"}},
				InitialState: map[string]json.RawMessage{"nullable": json.RawMessage("null"), "status": json.RawMessage(`"ready"`)},
				Rules: []AOSRule{{
					ID:                  "stock-positive",
					When:                []AOSCondition{{Path: "stock", Op: "gt", Value: json.RawMessage("0")}},
					ThenPath:            "status",
					ThenValue:           json.RawMessage(`"available"`),
					ThenOnIndeterminate: json.RawMessage(`"review"`),
				}},
			},
			{
				OID:       "alset:org:inventory:1",
				Name:      "inventory",
				Version:   "1.0.0",
				Kind:      "SERVICE",
				Contracts: []AOSContractRef{{Name: "inventory.v1", Version: "1.0", Role: "provides"}},
			},
			{
				OID:     "alset:org:dashboard:1",
				Name:    "dashboard",
				Version: "1.0.0",
				Kind:    "UI",
			},
		},
		Surfaces: map[string]AOSUINode{
			"alset:org:dashboard:1": {
				Type: "column",
				Kids: []AOSUINode{{
					Type: "button", Text: "Refresh", Emit: "inventory.refresh",
					Props: map[string]string{"radius": "8px"},
				}},
			},
		},
		Assemble: []string{"alset:org:worker:1", "alset:org:inventory:1"},
		Binds: []AOSContractBind{{
			Consumer: "alset:org:worker:1",
			Provider: "alset:org:inventory:1",
			Contract: "inventory.v1",
			Version:  "1.0",
		}},
		Tests: []AOSTestCase{{Name: "initial-status", Path: "status", Op: "eq", Want: json.RawMessage(`"ready"`)}},
		Deploy: &AOSDeployTarget{
			Name: "web", Devices: []string{"mobile", "desktop"}, OutDir: "./dist",
		},
		Meta: map[string]string{"source": "lispai-aos"},
	}
}

func TestAOSManifestCanonicalCIDIsStableAndVersionedUnderRootCID(t *testing.T) {
	manifest := validAOSManifestFixture()
	firstBytes, err := manifest.CanonicalBytes()
	if err != nil {
		t.Fatal(err)
	}
	firstCID, err := manifest.DefinitionCID()
	if err != nil {
		t.Fatal(err)
	}

	reordered := validAOSManifestFixture()
	reordered.Organisms[0], reordered.Organisms[2] = reordered.Organisms[2], reordered.Organisms[0]
	reordered.Organisms[2].Capabilities = []string{"inventory.write", "inventory.read"}
	reordered.Organisms[2].Goals = []string{"keep inventory consistent"}
	secondBytes, err := reordered.CanonicalBytes()
	if err != nil {
		t.Fatal(err)
	}
	secondCID, err := reordered.DefinitionCID()
	if err != nil {
		t.Fatal(err)
	}
	if string(firstBytes) != string(secondBytes) || firstCID != secondCID {
		t.Fatal("equivalent declaration sets did not produce canonical bytes and CID")
	}

	updated := manifest
	updated.Version = "1.1.0"
	updatedCID, err := updated.DefinitionCID()
	if err != nil {
		t.Fatal(err)
	}
	if updated.RootCID != manifest.RootCID {
		t.Fatal("manifest version update changed persistent organism identity")
	}
	if updatedCID == firstCID {
		t.Fatal("new manifest version reused the previous definition CID")
	}
}

func TestAOSManifestRejectsBrokenReferencesAndMalformedDeclarations(t *testing.T) {
	tests := []struct {
		name string
		edit func(*AOSManifest)
	}{
		{"wrong-schema", func(m *AOSManifest) { m.SchemaVersion++ }},
		{"missing-root", func(m *AOSManifest) { m.RootCID = "" }},
		{"duplicate-oid", func(m *AOSManifest) { m.Organisms = append(m.Organisms, m.Organisms[0]) }},
		{"unknown-assembly-member", func(m *AOSManifest) { m.Assemble = append(m.Assemble, "unknown") }},
		{"missing-provider-contract", func(m *AOSManifest) { m.Binds[0].Contract = "not-provided" }},
		{"invalid-rule-operator", func(m *AOSManifest) { m.Organisms[0].Rules[0].When[0].Op = "execute" }},
		{"invalid-json-value", func(m *AOSManifest) { m.Organisms[0].InitialState["broken"] = json.RawMessage("{") }},
		{"missing-active-surface", func(m *AOSManifest) { m.SurfaceOID = "unknown" }},
		{"invalid-test-op", func(m *AOSManifest) { m.Tests[0].Op = "run" }},
		{"invalid-contract-role", func(m *AOSManifest) { m.Organisms[0].Contracts[0].Role = "grants" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			manifest := validAOSManifestFixture()
			test.edit(&manifest)
			if err := manifest.Validate(); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("Validate() error = %v, want ErrInvalidConfig", err)
			}
		})
	}
}

func TestAOSManifestDeclarationsDoNotBecomeRuntimeAuthority(t *testing.T) {
	manifest := validAOSManifestFixture()
	if err := manifest.Validate(); err != nil {
		t.Fatal(err)
	}
	// The manifest schema contains descriptive capability strings only. PER
	// authorization remains owned by Authority and RequestTransition.
	encoded, err := manifest.CanonicalBytes()
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(encoded) {
		t.Fatal("canonical manifest is not valid JSON")
	}
	if manifest.Organisms[0].Capabilities[0] != "inventory.read" {
		t.Fatal("capability declaration was unexpectedly rewritten")
	}
}
