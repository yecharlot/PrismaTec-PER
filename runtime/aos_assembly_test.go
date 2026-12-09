package per

import (
	"reflect"
	"testing"
)

func TestAssembleAOSManifestProducesProviderBeforeConsumerPlan(t *testing.T) {
	manifest := validAOSManifestFixture()
	plan, err := AssembleAOSManifest(manifest)
	if err != nil { t.Fatal(err) }
	want := []string{"alset:org:inventory:1", "alset:org:worker:1"}
	if !reflect.DeepEqual(plan.Order, want) {
		t.Fatalf("order=%v, want %v", plan.Order, want)
	}
	if plan.RootCID != manifest.RootCID || plan.DefinitionCID == "" || plan.AssemblyCID == "" {
		t.Fatalf("missing identity/content linkage: %+v", plan)
	}
	if len(plan.Organisms) != 2 || len(plan.Bindings) != 1 {
		t.Fatalf("unexpected composition: organisms=%d bindings=%d", len(plan.Organisms), len(plan.Bindings))
	}
}

func TestAssembleAOSManifestIsDeterministicAcrossDeclarationOrder(t *testing.T) {
	first := validAOSManifestFixture()
	first.Assemble = nil // Empty assembly means all declared organisms.
	planA, err := AssembleAOSManifest(first)
	if err != nil { t.Fatal(err) }

	second := validAOSManifestFixture()
	second.Assemble = nil
	second.Organisms[0], second.Organisms[2] = second.Organisms[2], second.Organisms[0]
	planB, err := AssembleAOSManifest(second)
	if err != nil { t.Fatal(err) }
	if planA.AssemblyCID != planB.AssemblyCID || !reflect.DeepEqual(planA.Order, planB.Order) {
		t.Fatalf("assembly changed with declaration order: A=%+v B=%+v", planA, planB)
	}
}

func TestAssembleAOSManifestRejectsInvalidCompositionBoundaries(t *testing.T) {
	t.Run("partial binding", func(t *testing.T) {
		manifest := validAOSManifestFixture()
		manifest.Assemble = []string{"alset:org:worker:1"}
		if _, err := AssembleAOSManifest(manifest); err == nil {
			t.Fatal("assembly omitting bound provider was accepted")
		}
	})
	t.Run("duplicate member", func(t *testing.T) {
		manifest := validAOSManifestFixture()
		manifest.Assemble = append(manifest.Assemble, manifest.Assemble[0])
		if _, err := AssembleAOSManifest(manifest); err == nil {
			t.Fatal("duplicate assembly member was accepted")
		}
	})
	t.Run("cycle", func(t *testing.T) {
		manifest := validAOSManifestFixture()
		manifest.Assemble = nil
		manifest.Organisms[1].Contracts = append(manifest.Organisms[1].Contracts,
			AOSContractRef{Name:"worker.v1", Version:"1.0", Role:"requires"})
		manifest.Organisms[0].Contracts = append(manifest.Organisms[0].Contracts,
			AOSContractRef{Name:"worker.v1", Version:"1.0", Role:"provides"})
		manifest.Binds = append(manifest.Binds, AOSContractBind{
			Consumer:"alset:org:inventory:1", Provider:"alset:org:worker:1",
			Contract:"worker.v1", Version:"1.0",
		})
		if _, err := AssembleAOSManifest(manifest); err == nil {
			t.Fatal("cyclic assembly was accepted")
		}
	})
}

func TestAssembleAOSManifestDoesNotChangeIdentityOrGrantAuthority(t *testing.T) {
	manifest := validAOSManifestFixture()
	before, err := manifest.CanonicalBytes()
	if err != nil { t.Fatal(err) }
	plan, err := AssembleAOSManifest(manifest)
	if err != nil { t.Fatal(err) }
	after, err := manifest.CanonicalBytes()
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(before, after) || plan.RootCID != manifest.RootCID {
		t.Fatal("assembly mutated manifest or organism identity")
	}
	// The plan exposes declarations and explicit edges only; no capability,
	// actor, authority, or executable handler is synthesized.
}
