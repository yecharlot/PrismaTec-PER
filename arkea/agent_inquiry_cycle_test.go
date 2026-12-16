package arkea

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func agentInquiryCycleFixture(t *testing.T) (*per.Entity, *per.IPFSStore, CompositionHypothesis) {
	t.Helper()
	return agentInquiryCycleFixtureAt(t, filepath.Join(t.TempDir(), "agent-inquiry-cycle"))
}

func agentInquiryCycleFixtureAt(t *testing.T, path string) (*per.Entity, *per.IPFSStore, CompositionHypothesis) {
	t.Helper()
	ctx := context.Background()
	store, err := per.OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	entity, err := per.NewEntity(per.Config{
		Identity: per.Identity{RootCID: "root:agent-inquiry-cycle", NodeID: "node:agent-inquiry-cycle", PeerID: "peer:agent-inquiry-cycle"},
		Authority: per.NewAuthority("arkea-owner", map[string][]string{
			"arkea-owner": {"arkea:agent:write", "arkea:graph:append", "arkea:inquiry:append"},
		}),
		Authenticator: graphInquiryAuthenticator{},
		Persister:     store, Outbox: store, Initial: map[string]string{},
	})
	if err != nil {
		t.Fatal(err)
	}

	hypothesis := compositionHypothesisForTest(t)
	allFacts := make([]ReasoningFact, 0, len(hypothesis.Examples)*3)
	for _, example := range hypothesis.Examples {
		allFacts = append(allFacts, example.First, example.Second, example.Conclusion)
	}
	objects := make([]GraphObject, 0, len(allFacts)*2+1)
	evidenceCIDs := make([]string, 0, len(allFacts))
	for i, fact := range allFacts {
		observationID := fmt.Sprintf("agent-cycle-observation-%d", i)
		sourceID := fmt.Sprintf("agent-cycle-source-%d", i)
		evidencePayload, err := json.Marshal(GraphReasoningEvidence{
			ObservationID: observationID, SourceID: sourceID,
			Statement: fact.Statement, Value: fact.Value, Description: "test fixture evidence",
		})
		if err != nil {
			t.Fatal(err)
		}
		cid, err := store.PutBlock(ctx, evidencePayload)
		if err != nil {
			t.Fatal(err)
		}
		evidenceCIDs = append(evidenceCIDs, cid)
		referencePayload, err := json.Marshal(GraphEvidenceReference{
			ObservationID: observationID, SourceID: sourceID, ContentCID: cid,
		})
		if err != nil {
			t.Fatal(err)
		}
		evidenceObject, err := NewGraphObject(entity.Identity().RootCID, "evidence:"+observationID,
			GraphObjectEvidence, 1, referencePayload, nil, []string{cid})
		if err != nil {
			t.Fatal(err)
		}
		observationPayload, err := json.Marshal(GraphReasoningObservation{
			ObservationID: observationID, SourceID: sourceID,
			Statement: fact.Statement, Value: fact.Value,
		})
		if err != nil {
			t.Fatal(err)
		}
		observationObject, err := NewGraphObject(entity.Identity().RootCID, "observation:"+observationID,
			GraphObjectObservation, 1, observationPayload, nil, []string{cid})
		if err != nil {
			t.Fatal(err)
		}
		objects = append(objects, evidenceObject, observationObject)
		fact.EvidenceCIDs = []string{cid}
		allFacts[i] = fact
	}
	// Bind the hypothesis examples to the exact CID-addressed observations.
	cursor := 0
	for i := range hypothesis.Examples {
		hypothesis.Examples[i].First.EvidenceCIDs = []string{evidenceCIDs[cursor]}
		cursor++
		hypothesis.Examples[i].Second.EvidenceCIDs = []string{evidenceCIDs[cursor]}
		cursor++
		hypothesis.Examples[i].Conclusion.EvidenceCIDs = []string{evidenceCIDs[cursor]}
		cursor++
	}
	hypothesis.EvidenceCIDs = uniqueSorted(evidenceCIDs)
	hypothesisPayload, err := json.Marshal(struct {
		Hypothesis  CompositionHypothesis `json:"hypothesis"`
		SourceEvent string                `json:"source_event_id"`
		SourceCID   string                `json:"source_event_cid"`
		Revision    uint64                `json:"source_revision"`
		Kind        string                `json:"source_kind"`
	}{hypothesis, "source-event-agent-cycle", "source-cid-agent-cycle", 1, "hypothesis.revised"})
	if err != nil {
		t.Fatal(err)
	}
	hypothesisObject, err := NewGraphObject(entity.Identity().RootCID,
		"memory-hypothesis:"+hypothesis.Candidate.ID, GraphObjectHypothesis, 1,
		hypothesisPayload, nil, evidenceCIDs)
	if err != nil {
		t.Fatal(err)
	}
	objects = append(objects, hypothesisObject)
	graphStore, err := NewPERIntellectualGraph(entity, store, "arkea-owner", "arkea:graph:append")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := graphStore.Commit(ctx, GraphDelta{Objects: objects}, entity.Snapshot().Version,
		time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	state := PersistentAgentState{
		SchemaVersion: AgentStateSchemaVersion,
		RootCID:       entity.Identity().RootCID,
		Goals: []AgentGoal{{
			ID: "mission", Description: "Assess the network eligibility model",
			Priority: 10, Status: AgentGoalActive, HypothesisIDs: []string{hypothesis.Candidate.ID},
		}},
		Capabilities: []AgentCapability{{ID: "inspect", Description: "inspect committed graph observations"}},
	}
	if err := CommitPersistentAgentState(ctx, entity, "arkea-owner", "arkea:agent:write",
		entity.Snapshot().Version, state); err != nil {
		t.Fatal(err)
	}
	return entity, store, hypothesis
}

func TestPersistentAgentInquiryCycleCreatesBoundedSubgoalAndCommitsInquiry(t *testing.T) {
	ctx := context.Background()
	entity, store, hypothesis := agentInquiryCycleFixture(t)
	before := entity.Snapshot().Version
	result, err := RunPersistentAgentInquiryCycle(ctx, entity, store, "arkea-owner",
		"arkea:agent:write", "arkea:graph:append", "arkea:inquiry:append", 16,
		time.Date(2026, 12, 16, 13, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != AgentInquiryCommitted || result.RootCID != entity.Identity().RootCID ||
		result.InitialVersion != before || result.FinalVersion != entity.Snapshot().Version ||
		len(result.Subgoals) != 1 || result.Plan == nil || len(result.Plan.Plan.Questions) == 0 ||
		result.Event == nil || result.Event.Kind != "inquiry.plan.committed" {
		t.Fatalf("unexpected agent inquiry cycle result: %+v", result)
	}
	subgoal := result.Subgoals[0]
	if subgoal.ParentID != "mission" || subgoal.HypothesisID != hypothesis.Candidate.ID ||
		subgoal.Rationale == "" || subgoal.Status != AgentGoalActive {
		t.Fatalf("derived subgoal lost its parent or hypothesis provenance: %+v", subgoal)
	}
	state, err := LoadPersistentAgentState(entity)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Goals) != 2 || state.Goals[1].ID != subgoal.ID {
		t.Fatalf("derived subgoal was not committed through PER: %+v", state.Goals)
	}
	memory, err := NewPERActiveInquiryMemory(entity, store, "arkea-owner", "arkea:inquiry:append")
	if err != nil {
		t.Fatal(err)
	}
	records, err := memory.Records(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != len(result.Plan.Plan.Questions) {
		t.Fatalf("inquiry records=%d planned=%d", len(records), len(result.Plan.Plan.Questions))
	}
}

func TestPersistentAgentInquiryCycleRetryIsIdempotent(t *testing.T) {
	ctx := context.Background()
	entity, store, _ := agentInquiryCycleFixture(t)
	now := time.Date(2026, 12, 16, 14, 0, 0, 0, time.UTC)
	first, err := RunPersistentAgentInquiryCycle(ctx, entity, store, "arkea-owner",
		"arkea:agent:write", "arkea:graph:append", "arkea:inquiry:append", 16, now)
	if err != nil {
		t.Fatal(err)
	}
	version := entity.Snapshot().Version
	second, err := RunPersistentAgentInquiryCycle(ctx, entity, store, "arkea-owner",
		"arkea:agent:write", "arkea:graph:append", "arkea:inquiry:append", 16, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if second.Status != AgentInquiryAwaitingObservations || entity.Snapshot().Version != version ||
		len(second.Subgoals) != 0 || len(second.ExistingRecords) != len(first.Plan.Plan.Questions) {
		t.Fatalf("retry duplicated committed work: first=%+v second=%+v version=%d/%d",
			first, second, version, entity.Snapshot().Version)
	}
}

func TestPersistentAgentInquiryCycleSurvivesStoreReopenAndRecovery(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "agent-inquiry-cycle-recovery")
	entity, store, hypothesis := agentInquiryCycleFixtureAt(t, path)
	now := time.Date(2026, 12, 16, 16, 0, 0, 0, time.UTC)
	first, err := RunPersistentAgentInquiryCycle(ctx, entity, store, "arkea-owner",
		"arkea:agent:write", "arkea:graph:append", "arkea:inquiry:append", 16, now)
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != AgentInquiryCommitted || len(first.Subgoals) != 1 || first.Event == nil {
		t.Fatalf("initial inquiry cycle did not commit: %+v", first)
	}
	beforeVersion := entity.Snapshot().Version
	beforeHistory := len(entity.History())
	memory, err := NewPERActiveInquiryMemory(entity, store, "arkea-owner", "arkea:inquiry:append")
	if err != nil {
		t.Fatal(err)
	}
	beforeRecords, err := memory.Records(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(beforeRecords) == 0 {
		t.Fatal("expected committed inquiry records before restart")
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := per.OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	config := per.Config{
		Identity: per.Identity{
			RootCID: "root:agent-inquiry-cycle",
			NodeID:  "node:agent-inquiry-cycle",
			PeerID:  "peer:agent-inquiry-cycle",
		},
		Authority: per.NewAuthority("arkea-owner", map[string][]string{
			"arkea-owner": {"arkea:agent:write", "arkea:graph:append", "arkea:inquiry:append"},
		}),
		Authenticator: graphInquiryAuthenticator{},
		Persister:     reopened,
		Outbox:        reopened,
		Initial:       map[string]string{},
	}
	recovered, err := per.RecoverEntity(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Identity().RootCID != entity.Identity().RootCID ||
		recovered.Snapshot().Version != beforeVersion ||
		len(recovered.History()) != beforeHistory {
		t.Fatalf("recovered entity identity/version/history mismatch: root=%s version=%d history=%d",
			recovered.Identity().RootCID, recovered.Snapshot().Version, len(recovered.History()))
	}
	state, err := LoadPersistentAgentState(recovered)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Goals) != 2 || state.Goals[1].HypothesisID != hypothesis.Candidate.ID {
		t.Fatalf("derived inquiry subgoal was not recovered: %+v", state.Goals)
	}
	recoveredMemory, err := NewPERActiveInquiryMemory(recovered, reopened, "arkea-owner", "arkea:inquiry:append")
	if err != nil {
		t.Fatal(err)
	}
	recoveredRecords, err := recoveredMemory.Records(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(recoveredRecords) != len(beforeRecords) {
		t.Fatalf("recovered inquiry records=%d before restart=%d", len(recoveredRecords), len(beforeRecords))
	}
	recoveredGraph, err := NewPERIntellectualGraph(recovered, reopened, "arkea-owner", "arkea:graph:append")
	if err != nil {
		t.Fatal(err)
	}
	graph, err := recoveredGraph.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Objects) == 0 {
		t.Fatal("committed intellectual graph did not survive recovery")
	}

	version := recovered.Snapshot().Version
	retry, err := RunPersistentAgentInquiryCycle(ctx, recovered, reopened, "arkea-owner",
		"arkea:agent:write", "arkea:graph:append", "arkea:inquiry:append", 16, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if retry.Status != AgentInquiryAwaitingObservations || len(retry.Subgoals) != 0 ||
		recovered.Snapshot().Version != version || len(retry.ExistingRecords) != len(recoveredRecords) {
		t.Fatalf("post-recovery retry was not idempotent: result=%+v version=%d/%d",
			retry, version, recovered.Snapshot().Version)
	}
}

func TestPersistentAgentInquiryCycleRejectsUnboundHypothesisReference(t *testing.T) {
	ctx := context.Background()
	entity, store, _ := agentInquiryCycleFixture(t)
	state, err := LoadPersistentAgentState(entity)
	if err != nil {
		t.Fatal(err)
	}
	state.Goals[0].HypothesisIDs = []string{"not-in-graph"}
	state.LastDecision = nil
	if err := CommitPersistentAgentState(ctx, entity, "arkea-owner", "arkea:agent:write",
		entity.Snapshot().Version, state); err != nil {
		t.Fatal(err)
	}
	if _, err := RunPersistentAgentInquiryCycle(ctx, entity, store, "arkea-owner",
		"arkea:agent:write", "arkea:graph:append", "arkea:inquiry:append", 16,
		time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("agent goal referencing a hypothesis absent from the committed graph was accepted")
	}
}
