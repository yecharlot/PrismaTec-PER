package per

import (
	"context"
	"encoding/json"
	"testing"
)

func configureAOSGeneManifest(manifest *AOSManifest) {
	manifest.Organisms[0].Rules = []AOSRule{{
		ID:        "approve-aos-gene",
		When:      []AOSCondition{{Path: "status", Op: "eq", Value: json.RawMessage("\"ready\"")}},
		ThenPath:  "decision",
		ThenValue: json.RawMessage("\"committed\""),
	}}
}

func aosGeneFixture(t *testing.T) (*Entity, []CoreBelief, *IPFSStore, AOSManifest) {
	t.Helper()
	entity, beliefs, store := newLispGeneFixture(t)
	manifest := validAOSManifestFixture()
	manifest.RootCID = entity.Identity().RootCID
	configureAOSGeneManifest(&manifest)
	if _, err := entity.RequestTransition(context.Background(), TransitionRequest{
		ID: "aos-gene-definition", ActorID: "owner", Capability: "aos:define", ExpectedVersion: 0,
		Operation:     testOperation(func(*MutableState) error { return nil }),
		AOSDefinition: &manifest,
	}); err != nil {
		t.Fatal(err)
	}
	return entity, beliefs, store, manifest
}

func approvedAOSGeneEvaluation(t *testing.T, entity *Entity, manifest AOSManifest, beliefs []CoreBelief) MindEvaluation {
	t.Helper()
	evaluation, err := EvaluateAOSManifestMind(context.Background(), entity.Snapshot(), manifest, beliefs, MindOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return evaluation
}

func registerAOSGeneSet(t *testing.T) *AOSGeneRegistry {
	t.Helper()
	registry := NewAOSGeneRegistry()
	if err := registry.Register(AOSGeneRegistration{
		ProviderOID: "alset:org:inventory:1",
		Contract:    "inventory.v1",
		Version:     "1.0",
		Name:        "inventory.commit",
		TargetPath:  "decision",
		Effect:      AOSGeneSet,
	}); err != nil {
		t.Fatal(err)
	}
	return registry
}

func TestAOSGeneRegistryExecutesOnlyResolvedMindApprovedOperation(t *testing.T) {
	entity, beliefs, store, manifest := aosGeneFixture(t)
	defer store.Close()
	evaluation := approvedAOSGeneEvaluation(t, entity, manifest, beliefs)
	registry := registerAOSGeneSet(t)

	plan, err := PrepareAOSGenePlan(context.Background(), entity, manifest, registry,
		"alset:org:worker:1", "inventory.commit", evaluation, beliefs, "aos-gene-commit")
	if err != nil {
		t.Fatal(err)
	}
	request, err := plan.TransitionRequest("owner", "write")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	if got, ok := entity.Snapshot().Value("decision"); !ok || got != "committed" {
		t.Fatalf("AOS Gene result=%q exists=%v", got, ok)
	}
	if history := entity.CognitiveHistory(); len(history) != 1 ||
		history[0].TransitionID != "aos-gene-commit" {
		t.Fatalf("AOS Gene cognition not committed: %+v", history)
	}
}

func TestAOSGeneRejectsUncommittedOrStaleManifest(t *testing.T) {
	entity, beliefs, store, manifest := aosGeneFixture(t)
	defer store.Close()
	registry := registerAOSGeneSet(t)
	evaluation := approvedAOSGeneEvaluation(t, entity, manifest, beliefs)

	stale := manifest
	stale.Version = "9.0.0"
	if _, err := PrepareAOSGenePlan(context.Background(), entity, stale, registry,
		"alset:org:worker:1", "inventory.commit", evaluation, beliefs, "stale-definition"); err == nil {
		t.Fatal("same-RootCID but uncommitted AOS manifest was accepted")
	}

	uncommitted, uncommittedBeliefs, uncommittedStore := newLispGeneFixture(t)
	defer uncommittedStore.Close()
	uncommittedManifest := validAOSManifestFixture()
	uncommittedManifest.RootCID = uncommitted.Identity().RootCID
	configureAOSGeneManifest(&uncommittedManifest)
	uncommittedEvaluation := approvedAOSGeneEvaluation(t, uncommitted, uncommittedManifest, uncommittedBeliefs)
	if _, err := PrepareAOSGenePlan(context.Background(), uncommitted, uncommittedManifest, registry,
		"alset:org:worker:1", "inventory.commit", uncommittedEvaluation, uncommittedBeliefs, "missing-definition"); err == nil {
		t.Fatal("AOS Gene ran without a committed definition")
	}
}

func TestAOSGeneRejectsOrganismOutsideSelectedAssembly(t *testing.T) {
	entity, beliefs, store := newLispGeneFixture(t)
	defer store.Close()
	manifest := validAOSManifestFixture()
	manifest.RootCID = entity.Identity().RootCID
	configureAOSGeneManifest(&manifest)
	manifest.Assemble = []string{"alset:org:dashboard:1"}
	if _, err := entity.RequestTransition(context.Background(), TransitionRequest{
		ID: "aos-dashboard-only", ActorID: "owner", Capability: "aos:define", ExpectedVersion: 0,
		Operation:     testOperation(func(*MutableState) error { return nil }),
		AOSDefinition: &manifest,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareAOSGenePlan(context.Background(), entity, manifest, registerAOSGeneSet(t),
		"alset:org:worker:1", "inventory.commit",
		approvedAOSGeneEvaluation(t, entity, manifest, beliefs), beliefs, "unassembled-worker"); err == nil {
		t.Fatal("Gene prepared an operation for an organism outside the selected assembly")
	}
}

func TestAOSGeneUsesBoundedFractalResolutionAtMindBoundary(t *testing.T) {
	entity, beliefs, store, manifest := aosGeneFixture(t)
	defer store.Close()
	manifest.Organisms[0].Rules = []AOSRule{{
		ID:        "fractal-approval",
		When:      []AOSCondition{{Path: "unobserved", Op: "eq", Value: json.RawMessage("\"ready\"")}},
		ThenPath:  "decision",
		ThenValue: json.RawMessage("\"committed\""),
	}}
	if _, err := entity.RequestTransition(context.Background(), TransitionRequest{
		ID: "aos-fractal-definition", ActorID: "owner", Capability: "aos:define", ExpectedVersion: 1,
		Operation:     testOperation(func(*MutableState) error { return nil }),
		AOSDefinition: &manifest,
	}); err != nil {
		t.Fatal(err)
	}
	options := MindOptions{
		MaxFractalDepth: 1,
		MaxFractalSteps: 1,
		ResolveLevel: func(_ context.Context, request ZyrionResolutionRequest) (ZyrionValue, string, error) {
			if request.Scope != "rule" || request.RuleID != "alset:org:worker:1/fractal-approval" ||
				request.TargetPath != "decision" || request.Level != 1 {
				t.Fatalf("unexpected fractal resolution scope: %+v", request)
			}
			return ZyrionTrue, "bounded rule resolution", nil
		},
	}
	evaluation, err := EvaluateAOSManifestMind(context.Background(), entity.Snapshot(), manifest, beliefs, options)
	if err != nil {
		t.Fatal(err)
	}
	if evaluation.Value != ZyrionTrue || evaluation.Disposition != MindProposedActions {
		t.Fatalf("resolved Mind result=%+v", evaluation)
	}
	plan, err := PrepareAOSGenePlanWithMindOptions(context.Background(), entity, manifest,
		registerAOSGeneSet(t), "alset:org:worker:1", "inventory.commit", evaluation,
		options, beliefs, "fractal-gene-plan")
	if err != nil {
		t.Fatal(err)
	}
	request, err := plan.TransitionRequest("owner", "write")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(context.Background(), request); err != nil {
		t.Fatal(err)
	}
}

func TestAOSGeneRejectsForgedMindEvaluation(t *testing.T) {
	entity, beliefs, store, manifest := aosGeneFixture(t)
	defer store.Close()
	evaluation := approvedAOSGeneEvaluation(t, entity, manifest, beliefs)
	if len(evaluation.RuleResults) == 0 {
		t.Fatal("fixture did not produce a Mind rule result")
	}
	forged := evaluation
	forged.RuleResults = append([]ZyrionRuleResult(nil), evaluation.RuleResults...)
	forged.RuleResults[0].Value = ZyrionFalse
	if _, err := PrepareAOSGenePlan(context.Background(), entity, manifest, registerAOSGeneSet(t),
		"alset:org:worker:1", "inventory.commit", forged, beliefs, "forged-mind"); err == nil {
		t.Fatal("caller-modified Mind evaluation was accepted")
	}
}

func TestAOSGeneRejectsMissingRegistrationAndWrongMindTarget(t *testing.T) {
	entity, beliefs, store, manifest := aosGeneFixture(t)
	defer store.Close()
	evaluation := approvedAOSGeneEvaluation(t, entity, manifest, beliefs)

	t.Run("missing registration", func(t *testing.T) {
		if _, err := PrepareAOSGenePlan(context.Background(), entity, manifest, NewAOSGeneRegistry(),
			"alset:org:worker:1", "inventory.commit", evaluation, beliefs, "missing-registration"); err == nil {
			t.Fatal("unregistered provider operation was accepted")
		}
	})
	t.Run("wrong target", func(t *testing.T) {
		registry := registerAOSGeneSet(t)
		registry.registrations[aosGeneRegistrationKey("alset:org:inventory:1", "inventory.v1", "1.0", "inventory.commit")] =
			AOSGeneRegistration{ProviderOID: "alset:org:inventory:1", Contract: "inventory.v1", Version: "1.0",
				Name: "inventory.commit", TargetPath: "stock", Effect: AOSGeneSet}
		if _, err := PrepareAOSGenePlan(context.Background(), entity, manifest, registry,
			"alset:org:worker:1", "inventory.commit", evaluation, beliefs, "wrong-target"); err == nil {
			t.Fatal("Mind action for another path was accepted")
		}
	})
}

func TestAOSGeneRejectsIndeterminateMindAndForeignRoot(t *testing.T) {
	entity, beliefs, store, manifest := aosGeneFixture(t)
	defer store.Close()
	registry := registerAOSGeneSet(t)

	indeterminate, err := EvaluateMind(context.Background(), entity.Snapshot(), beliefs, []MindRule{{
		Rule: ZyrionRule{
			ID:         "indeterminate-rule",
			Conditions: []ZyrionCondition{{Path: "missing", Operator: "eq", Expected: "ready"}},
			ThenValue:  "committed",
		},
		TargetPath: "decision",
	}}, MindOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if indeterminate.Disposition != MindNeedsEvaluation {
		t.Fatalf("Mind disposition=%v, want MindNeedsEvaluation", indeterminate.Disposition)
	}
	if _, err := PrepareAOSGenePlan(context.Background(), entity, manifest, registry,
		"alset:org:worker:1", "inventory.commit", indeterminate, beliefs, "indeterminate"); err == nil {
		t.Fatal("indeterminate Zyrion result produced an executable Gene plan")
	}

	foreign := manifest
	foreign.RootCID = RootCID("root:foreign")
	if _, err := PrepareAOSGenePlan(context.Background(), entity, foreign, registry,
		"alset:org:worker:1", "inventory.commit", approvedAOSGeneEvaluation(t, entity, manifest, beliefs),
		beliefs, "foreign-root"); err == nil {
		t.Fatal("foreign RootCID manifest was accepted")
	}
}

func TestAOSGeneTransitionStillRequiresPERAuthority(t *testing.T) {
	entity, beliefs, store, manifest := aosGeneFixture(t)
	defer store.Close()
	plan, err := PrepareAOSGenePlan(context.Background(), entity, manifest, registerAOSGeneSet(t),
		"alset:org:worker:1", "inventory.commit",
		approvedAOSGeneEvaluation(t, entity, manifest, beliefs), beliefs, "authority-gate")
	if err != nil {
		t.Fatal(err)
	}
	request, err := plan.TransitionRequest("intruder", "write")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(context.Background(), request); err != ErrUnauthorized {
		t.Fatalf("unauthorized AOS Gene transition error=%v, want ErrUnauthorized", err)
	}
	if entity.Snapshot().Version != 1 {
		t.Fatal("unauthorized AOS Gene transition changed entity state")
	}
}

func TestAOSGeneRegistryRejectsDuplicateAndInvalidEffects(t *testing.T) {
	registry := NewAOSGeneRegistry()
	registration := AOSGeneRegistration{
		ProviderOID: "provider", Contract: "contract.v1", Version: "1.0",
		Name: "write", TargetPath: "value", Effect: AOSGeneSet,
	}
	if err := registry.Register(registration); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(registration); err == nil {
		t.Fatal("duplicate registration was accepted")
	}
	if err := registry.Register(AOSGeneRegistration{
		ProviderOID: "provider", Contract: "contract.v1", Version: "1.0",
		Name: "unsafe", TargetPath: "value", Effect: AOSGeneEffect("execute-arbitrary"),
	}); err == nil {
		t.Fatal("unknown operation effect was accepted")
	}
}

func TestAOSGenePlanDoesNotMutateEntityDuringPreparation(t *testing.T) {
	entity, beliefs, store, manifest := aosGeneFixture(t)
	defer store.Close()
	before := entity.Snapshot()
	_, err := PrepareAOSGenePlan(context.Background(), entity, manifest, registerAOSGeneSet(t),
		"alset:org:worker:1", "inventory.commit",
		approvedAOSGeneEvaluation(t, entity, manifest, beliefs), beliefs, "prepare-only")
	if err != nil {
		t.Fatal(err)
	}
	if entity.Snapshot().Version != before.Version || entity.Snapshot().Data()["decision"] != "" {
		t.Fatal("Gene preparation mutated persistent entity state")
	}
}
