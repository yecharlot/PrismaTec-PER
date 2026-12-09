package per

import "testing"

func TestResolveAOSContractsRequiresExplicitExactBinding(t *testing.T) {
	manifest := validAOSManifestFixture()
	resolved, err := ResolveAOSContracts(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved) != 1 {
		t.Fatalf("resolved bindings=%d, want 1", len(resolved))
	}
	got := resolved[0]
	if got.ConsumerOID != "alset:org:worker:1" ||
		got.ProviderOID != "alset:org:inventory:1" ||
		got.Contract != "inventory.v1" || got.Version != "1.0" {
		t.Fatalf("unexpected resolved binding: %+v", got)
	}
}

func TestResolveAOSContractsRejectsMissingBinding(t *testing.T) {
	manifest := validAOSManifestFixture()
	manifest.Binds = nil
	if _, err := ResolveAOSContracts(manifest); err == nil {
		t.Fatal("unbound requires declaration was accepted")
	}
}

func TestResolveAOSContractsRejectsDuplicateAndIncompatibleBindings(t *testing.T) {
	t.Run("duplicate", func(t *testing.T) {
		manifest := validAOSManifestFixture()
		manifest.Binds = append(manifest.Binds, manifest.Binds[0])
		if _, err := ResolveAOSContracts(manifest); err == nil {
			t.Fatal("duplicate binding was accepted")
		}
	})
	t.Run("version mismatch", func(t *testing.T) {
		manifest := validAOSManifestFixture()
		manifest.Binds[0].Version = "2.0"
		if _, err := ResolveAOSContracts(manifest); err == nil {
			t.Fatal("incompatible contract version was accepted")
		}
	})
	t.Run("wrong provider", func(t *testing.T) {
		manifest := validAOSManifestFixture()
		manifest.Binds[0].Provider = "alset:org:dashboard:1"
		if _, err := ResolveAOSContracts(manifest); err == nil {
			t.Fatal("provider without provides declaration was accepted")
		}
	})
}

func TestResolveAOSContractsDoesNotInventBindings(t *testing.T) {
	manifest := validAOSManifestFixture()
	manifest.Binds = nil
	manifest.Organisms[0].Contracts = nil
	resolved, err := ResolveAOSContracts(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved) != 0 {
		t.Fatalf("resolver invented bindings: %+v", resolved)
	}
}
