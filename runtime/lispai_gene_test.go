package per

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func newLispGeneFixture(t *testing.T) (*Entity, []CoreBelief, *IPFSStore) {
	t.Helper()
	store := openIPFSStoreAt(t, filepath.Join(t.TempDir(), "lisp-gene-store"))
	config := ipfsConfig(store)
	config.Initial["status"] = "ready"
	config.Initial["obsolete"] = "old-value"
	entity, err := NewEntity(config)
	if err != nil {
		t.Fatal(err)
	}
	observedAt := time.Date(2026, 12, 8, 18, 0, 0, 0, time.UTC)
	evidenceCID, err := store.PutBlock(context.Background(), []byte("LISPAI Gene integration observation"))
	if err != nil {
		t.Fatal(err)
	}
	belief, err := NewCoreBelief(entity.Identity().RootCID, "organism-1", "status", "ready",
		CoreEpistemicAffirmed,
		[]CoreEvidenceRef{{CID: evidenceCID, SourceKind: "integration", SourceID: "lisp-gene-test", ObservedAt: observedAt}},
		observedAt)
	if err != nil {
		t.Fatal(err)
	}
	return entity, []CoreBelief{belief}, store
}

func TestLispGenePlanRoutesRememberThroughMindAndCommitBoundary(t *testing.T) {
	ctx := context.Background()
	entity, beliefs, store := newLispGeneFixture(t)
	defer store.Close()

	plan, err := PrepareLispGenePlan(ctx, entity, "(recordar decision \"accepted\")", beliefs,
		[]MindRule{{
			Rule: ZyrionRule{
				ID:         "approve-decision",
				Conditions: []ZyrionCondition{{Path: "status", Operator: "eq", Expected: "ready"}},
				ThenValue:  "\"accepted\"",
			},
			TargetPath: "decision",
		}},
		"lisp-gene-remember", LispGeneOptions{})
	if err != nil {
		t.Fatal(err)
	}
	request, err := plan.TransitionRequest("owner", "write")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, request); err != nil {
		t.Fatal(err)
	}
	if got, ok := entity.Snapshot().Value("decision"); !ok || got != "\"accepted\"" {
		t.Fatalf("committed LISPAI value=%q exists=%v", got, ok)
	}
	history := entity.CognitiveHistory()
	if len(history) != 1 || history[0].TransitionID != "lisp-gene-remember" {
		t.Fatalf("LISPAI/Mind provenance was not committed: %+v", history)
	}
}

func TestLispGenePlanRoutesDeleteThroughMindAndCommitBoundary(t *testing.T) {
	ctx := context.Background()
	entity, beliefs, store := newLispGeneFixture(t)
	defer store.Close()

	plan, err := PrepareLispGenePlan(ctx, entity, "(borrar obsolete)", beliefs,
		[]MindRule{{
			Rule: ZyrionRule{
				ID:         "approve-delete",
				Conditions: []ZyrionCondition{{Path: "status", Operator: "eq", Expected: "ready"}},
				ThenValue:  "",
			},
			TargetPath: "obsolete",
		}},
		"lisp-gene-delete", LispGeneOptions{})
	if err != nil {
		t.Fatal(err)
	}
	request, err := plan.TransitionRequest("owner", "write")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, request); err != nil {
		t.Fatal(err)
	}
	if _, exists := entity.Snapshot().Value("obsolete"); exists {
		t.Fatal("approved LISPAI deletion was not applied")
	}
}

func TestLispGenePlanRejectsUnapprovedAndMultipleEffects(t *testing.T) {
	ctx := context.Background()
	entity, beliefs, store := newLispGeneFixture(t)
	defer store.Close()

	rules := []MindRule{{
		Rule: ZyrionRule{
			ID:         "false-domain-rule",
			Conditions: []ZyrionCondition{{Path: "status", Operator: "eq", Expected: "blocked"}},
			ThenValue:  "\"accepted\"",
		},
		TargetPath: "decision",
	}}
	if _, err := PrepareLispGenePlan(ctx, entity, "(recordar decision \"accepted\")", beliefs,
		rules, "lisp-gene-unapproved", LispGeneOptions{}); err == nil {
		t.Fatal("LISPAI proposal bypassed a False Mind/Zyrion rule")
	}
	multiRules := []MindRule{
		{
			Rule: ZyrionRule{
				ID:         "approve-first",
				Conditions: []ZyrionCondition{{Path: "status", Operator: "eq", Expected: "ready"}},
				ThenValue:  "1",
			},
			TargetPath: "first",
		},
		{
			Rule: ZyrionRule{
				ID:         "approve-second",
				Conditions: []ZyrionCondition{{Path: "status", Operator: "eq", Expected: "ready"}},
				ThenValue:  "2",
			},
			TargetPath: "second",
		},
	}
	plan, err := PrepareLispGenePlan(ctx, entity,
		"(secuencia (recordar first 1) (recordar second 2))", beliefs,
		multiRules, "lisp-gene-multiple", LispGeneOptions{})
	if err != nil {
		t.Fatalf("multi-effect LISPAI plan was rejected: %v", err)
	}
	if len(plan.Proposals()) != 2 || len(plan.Cognition().AcceptedProposals) != 2 {
		t.Fatalf("multi-effect plan lost proposal/action linkage: proposals=%+v cognition=%+v", plan.Proposals(), plan.Cognition().AcceptedProposals)
	}
	if entity.Snapshot().Version != 0 {
		t.Fatal("planning modified entity state")
	}
	forgedRequest, err := plan.TransitionRequest("owner", "write")
	if err != nil {
		t.Fatal(err)
	}
	forgedRequest.Cognition.AcceptedProposals = forgedRequest.Cognition.AcceptedProposals[:1]
	if _, err := entity.RequestTransition(ctx, forgedRequest); err == nil {
		t.Fatal("transition accepted a truncated Mind approval set")
	}
	if entity.Snapshot().Version != 0 {
		t.Fatal("rejected partial approval set changed committed state")
	}
	request, err := plan.TransitionRequest("owner", "write")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, request); err != nil {
		t.Fatalf("atomic multi-effect transition failed: %v", err)
	}
	snapshot := entity.Snapshot()
	if snapshot.Version != 1 {
		t.Fatalf("multi-effect sequence advanced %d versions, want exactly 1", snapshot.Version)
	}
	if first, ok := snapshot.Value("first"); !ok || first != "1" {
		t.Fatalf("first effect missing: %q/%v", first, ok)
	}
	if second, ok := snapshot.Value("second"); !ok || second != "2" {
		t.Fatalf("second effect missing: %q/%v", second, ok)
	}
	history := entity.CognitiveHistory()
	if len(history) != 1 || len(history[0].AcceptedProposals) != 2 {
		t.Fatalf("atomic cognitive provenance missing accepted action batch: %+v", history)
	}
}

func TestLispGenePlanCannotBypassEntityAuthority(t *testing.T) {
	ctx := context.Background()
	entity, beliefs, store := newLispGeneFixture(t)
	defer store.Close()

	plan, err := PrepareLispGenePlan(ctx, entity, "(recordar decision \"accepted\")", beliefs,
		[]MindRule{{
			Rule: ZyrionRule{
				ID:         "approve-decision",
				Conditions: []ZyrionCondition{{Path: "status", Operator: "eq", Expected: "ready"}},
				ThenValue:  "\"accepted\"",
			},
			TargetPath: "decision",
		}},
		"lisp-gene-denied", LispGeneOptions{})
	if err != nil {
		t.Fatal(err)
	}
	request, err := plan.TransitionRequest("intruder", "write")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, request); err != ErrUnauthorized {
		t.Fatalf("unauthorized Gene commit error=%v, want ErrUnauthorized", err)
	}
	if entity.Snapshot().Version != 0 {
		t.Fatal("unauthorized Gene advanced the entity")
	}
}

func TestLispGenePlanKeepsIndeterminateAsSinkUntilBoundedFractalResolution(t *testing.T) {
	ctx := context.Background()
	entity, beliefs, store := newLispGeneFixture(t)
	defer store.Close()

	unknown := beliefs[0].Clone()
	unknown.Value = CoreEpistemicUnknown
	beliefs = []CoreBelief{unknown}
	rules := []MindRule{{
		Rule: ZyrionRule{
			ID:         "approve-after-resolution",
			Conditions: []ZyrionCondition{{Path: "status", Operator: "eq", Expected: "ready"}},
			ThenValue:  "\"accepted\"",
		},
		TargetPath: "decision",
	}}

	if _, err := PrepareLispGenePlan(ctx, entity, "(recordar decision \"accepted\")", beliefs,
		rules, "lisp-gene-indeterminate", LispGeneOptions{}); err == nil {
		t.Fatal("unresolved Core Unknown / Zyrion 2 produced a Gene plan")
	}

	options := LispGeneOptions{Mind: MindOptions{
		MaxFractalDepth: 1,
		MaxFractalSteps: 1,
		ResolveLevel: func(_ context.Context, request ZyrionResolutionRequest) (ZyrionValue, string, error) {
			if request.Scope != "belief" || request.Level != 1 || request.Previous != ZyrionIndeterminate {
				t.Fatalf("unexpected fractal request: %+v", request)
			}
			return ZyrionTrue, "explicitly-resolved-test-evidence", nil
		},
	}}
	plan, err := PrepareLispGenePlan(ctx, entity, "(recordar decision \"accepted\")", beliefs,
		rules, "lisp-gene-fractal-resolved", options)
	if err != nil {
		t.Fatalf("bounded True resolution did not permit a proposal: %v", err)
	}
	if plan.Cognition().Inference.Value != ZyrionTrue {
		t.Fatalf("cognitive record did not preserve resolved True: %+v", plan.Cognition())
	}
	request, err := plan.TransitionRequest("owner", "write")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, request); err != nil {
		t.Fatal(err)
	}
	if got, ok := entity.Snapshot().Value("decision"); !ok || got != "\"accepted\"" {
		t.Fatalf("resolved LISPAI Gene result=%q exists=%v", got, ok)
	}
}


func TestLispGeneOperationPrevalidatesWholeBatchBeforeDraftMutation(t *testing.T) {
	draft := &MutableState{values: map[string]string{"stable": "before"}}
	operation := LispGeneOperation{
		proposals: []LispProposal{
			{Kind: LispProposalRemember, Key: "stable", Value: "after"},
			{Kind: LispProposalRemember, Key: "other", Value: "must-not-apply"},
		},
		actions: []MindActionRequest{
			{TargetPath: "stable", Value: "after"},
			{TargetPath: "wrong-target", Value: "must-not-apply"},
		},
	}
	if err := operation.Apply(draft); err == nil {
		t.Fatal("Gene accepted a batch with a mismatched second action")
	}
	if got, _ := draft.Value("stable"); got != "before" {
		t.Fatalf("batch partially mutated draft before validation: %q", got)
	}
	if _, exists := draft.Value("other"); exists {
		t.Fatal("later invalid proposal was applied")
	}
}
