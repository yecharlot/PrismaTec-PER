package arkea

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

type graphInquiryAuthenticator struct{}

func (graphInquiryAuthenticator) Authenticate(context.Context, string) error { return nil }

func graphInquiryFixture(t *testing.T) (*PERIntellectualGraph, *PERActiveInquiryMemory, *per.Entity, CompositionHypothesis, []ReasoningFact) {
	t.Helper()
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "graph-inquiry"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	entity, err := per.NewEntity(per.Config{
		Identity: per.Identity{RootCID: "root:arkea-graph-inquiry-test", NodeID: "node:graph-inquiry-test", PeerID: "peer:graph-inquiry-test"},
		Authority: per.NewAuthority("arkea-owner", map[string][]string{
			"arkea-owner": {"arkea:graph:append", "arkea:inquiry:append"},
		}),
		Authenticator: graphInquiryAuthenticator{},
		Persister:     store, Outbox: store, Initial: map[string]string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	graphStore, err := NewPERIntellectualGraph(entity, store, "arkea-owner", "arkea:graph:append")
	if err != nil {
		t.Fatal(err)
	}
	memory, err := NewPERActiveInquiryMemory(entity, store, "arkea-owner", "arkea:inquiry:append")
	if err != nil {
		t.Fatal(err)
	}
	hypothesis := compositionHypothesisForTest(t)
	payload, err := json.Marshal(struct {
		Hypothesis  CompositionHypothesis `json:"hypothesis"`
		SourceEvent string                `json:"source_event_id"`
	}{Hypothesis: hypothesis, SourceEvent: "revision-event-1"})
	if err != nil {
		t.Fatal(err)
	}
	hypothesisObject, err := NewGraphObject(entity.Identity().RootCID, "memory-hypothesis:"+hypothesis.Candidate.ID, GraphObjectHypothesis, 1, payload, nil, []string{"memory-event-cid-1"})
	if err != nil {
		t.Fatal(err)
	}
	observationObject, err := NewGraphObject(entity.Identity().RootCID, "observation-bundle", GraphObjectObservation, 1, json.RawMessage(`{"kind":"test-fixture"}`), nil, []string{"e1", "e2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := graphStore.Commit(ctx, GraphDelta{Objects: []GraphObject{hypothesisObject, observationObject}}, entity.Snapshot().Version, time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	facts := []ReasoningFact{
		{Statement: Statement{"u", "owns", "v"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
		{Statement: Statement{"v", "located-in", "w"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e2"}},
	}
	return graphStore, memory, entity, hypothesis, facts
}

func TestGraphActiveInquiryPlanBindsCommittedGraphAndPersistsThroughPER(t *testing.T) {
	ctx := context.Background()
	graphStore, memory, entity, hypothesis, facts := graphInquiryFixture(t)
	plan, err := graphStore.PlanGraphActiveInquiries(ctx, []CompositionHypothesis{hypothesis}, facts, 8)
	if err != nil {
		t.Fatal(err)
	}
	if plan.RootCID != string(entity.Identity().RootCID) || plan.EntityVersion != entity.Snapshot().Version ||
		plan.GraphDigest == "" || len(plan.HypothesisRefs) != 1 || len(plan.Plan.Questions) == 0 {
		t.Fatalf("graph plan lost its snapshot binding: %+v", plan)
	}
	for _, question := range plan.Plan.Questions {
		if !strings.Contains(question.Rationale, plan.GraphDigest) ||
			!graphInquiryContainsString(question.EvidenceCIDs, "memory-event-cid-1") {
			t.Fatalf("question omitted graph provenance: %+v", question)
		}
	}
	opened, err := CommitGraphActiveInquiryPlan(ctx, graphStore, memory, plan, time.Date(2026, 12, 16, 11, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if opened.Kind != "inquiry.plan.committed" || opened.EventCID == "" {
		t.Fatalf("graph inquiry plan was not committed by PER: %+v", opened)
	}
	records, err := memory.Records(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != len(plan.Plan.Questions) {
		t.Fatalf("persisted records=%d questions=%d", len(records), len(plan.Plan.Questions))
	}
}

func TestGraphActiveInquiryRejectsUnboundFactsAndHypotheses(t *testing.T) {
	ctx := context.Background()
	graphStore, _, _, hypothesis, facts := graphInquiryFixture(t)
	unbound := append([]ReasoningFact(nil), facts...)
	unbound[0].EvidenceCIDs = []string{"not-in-graph"}
	if _, err := graphStore.PlanGraphActiveInquiries(ctx, []CompositionHypothesis{hypothesis}, unbound, 8); err == nil {
		t.Fatal("fact with evidence absent from graph was accepted")
	}
	altered := hypothesis
	altered.Candidate.ID += "-altered"
	if _, err := graphStore.PlanGraphActiveInquiries(ctx, []CompositionHypothesis{altered}, facts, 8); err == nil {
		t.Fatal("hypothesis not committed in graph was accepted")
	}
}

func TestGraphActiveInquiryCommitRejectsStaleGraphSnapshot(t *testing.T) {
	ctx := context.Background()
	graphStore, memory, entity, hypothesis, facts := graphInquiryFixture(t)
	plan, err := graphStore.PlanGraphActiveInquiries(ctx, []CompositionHypothesis{hypothesis}, facts, 8)
	if err != nil {
		t.Fatal(err)
	}
	extra, err := NewGraphObject(entity.Identity().RootCID, "later-observation", GraphObjectObservation, 1, json.RawMessage(`{"later":true}`), nil, []string{"e3"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := graphStore.Commit(ctx, GraphDelta{Objects: []GraphObject{extra}}, entity.Snapshot().Version, time.Date(2026, 12, 16, 11, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if _, err := CommitGraphActiveInquiryPlan(ctx, graphStore, memory, plan, time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("stale graph snapshot was committed")
	}
}

func TestGraphActiveInquiryCommitRejectsTamperedPlan(t *testing.T) {
	ctx := context.Background()
	graphStore, memory, _, hypothesis, facts := graphInquiryFixture(t)
	plan, err := graphStore.PlanGraphActiveInquiries(ctx, []CompositionHypothesis{hypothesis}, facts, 8)
	if err != nil {
		t.Fatal(err)
	}
	plan.Plan.Questions[0].Rationale += " altered"
	if _, err := CommitGraphActiveInquiryPlan(ctx, graphStore, memory, plan, time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("tampered inquiry plan was committed")
	}
}

func graphInquiryContainsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func TestGraphActiveInquiryCommitRejectsTamperedHypothesisReference(t *testing.T) {
	ctx := context.Background()
	graphStore, memory, _, hypothesis, facts := graphInquiryFixture(t)
	plan, err := graphStore.PlanGraphActiveInquiries(ctx, []CompositionHypothesis{hypothesis}, facts, 8)
	if err != nil {
		t.Fatal(err)
	}
	plan.HypothesisRefs[0].Version++
	if _, err := CommitGraphActiveInquiryPlan(ctx, graphStore, memory, plan, time.Date(2026, 12, 16, 13, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("tampered graph hypothesis reference was committed")
	}
}

func TestGraphActiveInquiryCommitRequiresSharedIPFSStore(t *testing.T) {
	ctx := context.Background()
	graphStore, _, entity, hypothesis, facts := graphInquiryFixture(t)
	plan, err := graphStore.PlanGraphActiveInquiries(ctx, []CompositionHypothesis{hypothesis}, facts, 8)
	if err != nil {
		t.Fatal(err)
	}
	otherStore, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "different-store"))
	if err != nil {
		t.Fatal(err)
	}
	defer otherStore.Close()
	otherMemory, err := NewPERActiveInquiryMemory(entity, otherStore, "arkea-owner", "arkea:inquiry:append")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CommitGraphActiveInquiryPlan(ctx, graphStore, otherMemory, plan, time.Date(2026, 12, 16, 14, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("inquiry commit with a different IPFS store was accepted")
	}
}
