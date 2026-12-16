package arkea

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func intellectualTestConfig(store *per.IPFSStore) per.Config {
	return per.Config{
		Identity:      per.Identity{RootCID: "root:arkea-intellectual-test", NodeID: "node:test", PeerID: "peer:test"},
		Authority:     per.NewAuthority("arkea-owner", nil),
		Authenticator: acipTestAuthenticator{},
		Persister:     store,
		Outbox:        store,
		Initial:       map[string]string{},
	}
}

func intellectualTestHypothesis(t *testing.T) CompositionHypothesis {
	t.Helper()
	facts := []ReasoningFact{
		{Statement: Statement{"a", "owns", "b"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
		{Statement: Statement{"b", "located-in", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e2"}},
		{Statement: Statement{"a", "eligible-for", "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e3"}},
		{Statement: Statement{"d", "owns", "e"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e4"}},
		{Statement: Statement{"e", "located-in", "f"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e5"}},
		{Statement: Statement{"d", "eligible-for", "f"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e6"}},
	}
	hypotheses, err := DiscoverCompositions(facts, RuleDiscoveryOptions{MinSupport: 2, MaxCandidates: 16})
	if err != nil || len(hypotheses) != 1 {
		t.Fatalf("discover fixture: hypotheses=%+v err=%v", hypotheses, err)
	}
	return hypotheses[0]
}

func TestPERIntellectualMemoryPersistsAndReplaysHypothesisRevisions(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "intellectual-store")
	store, err := per.OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
	entity, err := per.NewEntity(intellectualTestConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	memory, err := NewPERIntellectualMemory(entity, store, "arkea-owner", "arkea:intellectual:append")
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	initial := intellectualTestHypothesis(t)
	created, err := memory.RegisterHypothesis(ctx, initial, 0, now)
	if err != nil {
		t.Fatal(err)
	}
	if created.Revision != 1 || entity.Snapshot().Version != 1 {
		t.Fatalf("created revision/version = %d/%d", created.Revision, entity.Snapshot().Version)
	}

	observation := []ReasoningFact{{
		Statement: Statement{"a", "owns", "b"}, Value: per.ZyrionTrue,
		EvidenceCIDs: []string{"e1", "e1-independent"},
	}}
	reassessment, err := ReassessCompositionHypothesis(initial, observation)
	if err != nil {
		t.Fatal(err)
	}
	committed, err := memory.CommitReassessment(ctx, initial, reassessment, 1, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if committed.Revision != 2 || committed.PreviousRevisionCID != created.EventCID || entity.Snapshot().Version != 2 {
		t.Fatalf("committed revision metadata is inconsistent: %+v version=%d", committed, entity.Snapshot().Version)
	}
	if committed.Reassessment == nil || len(committed.Reassessment.Observations) != 1 {
		t.Fatal("committed revision did not retain the observations needed for deterministic replay")
	}
	events, err := memory.Events(ctx)
	if err != nil || len(events) != 2 {
		t.Fatalf("events=%d err=%v", len(events), err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := per.OpenIPFSStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	recovered, err := per.RecoverEntity(ctx, intellectualTestConfig(reopened))
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := NewPERIntellectualMemory(recovered, reopened, "arkea-owner", "arkea:intellectual:append")
	if err != nil {
		t.Fatal(err)
	}
	latest, ok, err := restarted.Latest(ctx, initial.Candidate.ID)
	if err != nil || !ok {
		t.Fatalf("latest revision unavailable: ok=%t err=%v", ok, err)
	}
	if latest.Revision != 2 || latest.Hypothesis.Support != initial.Support ||
		len(latest.Hypothesis.EvidenceCIDs) != len(initial.EvidenceCIDs)+1 {
		t.Fatalf("recovered intellectual state differs from committed revision: %+v", latest)
	}
	history, err := restarted.History(ctx, initial.Candidate.ID)
	if err != nil || len(history) != 2 {
		t.Fatalf("history=%d err=%v", len(history), err)
	}
	if recovered.Snapshot().Version != 2 || len(recovered.History()) != 2 {
		t.Fatalf("PER recovery version/history = %d/%d", recovered.Snapshot().Version, len(recovered.History()))
	}
}

func TestPERIntellectualMemoryRejectsUncommittedOrForgedReassessment(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "intellectual-unauthorized"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	config := intellectualTestConfig(store)
	config.Authority = per.NewAuthority("different-owner", nil)
	entity, err := per.NewEntity(config)
	if err != nil {
		t.Fatal(err)
	}
	memory, err := NewPERIntellectualMemory(entity, store, "untrusted-model", "arkea:intellectual:append")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := memory.RegisterHypothesis(ctx, intellectualTestHypothesis(t), 0, time.Now().UTC()); err == nil {
		t.Fatal("unauthorized actor committed an intellectual revision")
	}
	if entity.Snapshot().Version != 0 || len(entity.History()) != 0 {
		t.Fatal("unauthorized intellectual update changed committed PER state")
	}
}

func TestPERIntellectualMemoryRejectsForgedRevisionPayload(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "intellectual-forged"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	entity, err := per.NewEntity(intellectualTestConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	memory, err := NewPERIntellectualMemory(entity, store, "arkea-owner", "arkea:intellectual:append")
	if err != nil {
		t.Fatal(err)
	}
	initial := intellectualTestHypothesis(t)
	if _, err := memory.RegisterHypothesis(ctx, initial, 0, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	result, err := ReassessCompositionHypothesis(initial, []ReasoningFact{{
		Statement: Statement{"a", "owns", "b"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1-new"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	result.NewEvidenceCIDs = []string{"forged-evidence"}
	if _, err := memory.CommitReassessment(ctx, initial, result, 1, time.Now().UTC()); err == nil {
		t.Fatal("forged hypothesis result was committed")
	}
	if entity.Snapshot().Version != 1 {
		t.Fatal("rejected reassessment changed PER state")
	}
}
