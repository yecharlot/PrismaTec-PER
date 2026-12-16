package arkea

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestPERActiveInquiryMemoryPersistsPendingAndAnsweredLifecycle(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "active-inquiry-memory"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	entity, err := per.NewEntity(intellectualTestConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	memory, err := NewPERActiveInquiryMemory(entity, store, "arkea-owner", "arkea:inquiry:append")
	if err != nil {
		t.Fatal(err)
	}

	hypothesis := intellectualTestHypothesis(t)
	facts := []ReasoningFact{
		{Statement: Statement{"u", "owns", "v"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
		{Statement: Statement{"v", "located-in", "w"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e2"}},
	}
	plan, err := PlanActiveInquiries([]CompositionHypothesis{hypothesis}, facts, 8)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Questions) == 0 {
		t.Fatal("fixture must generate at least one inquiry")
	}
	now := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)
	opened, err := memory.CommitPlan(ctx, plan, entity.Snapshot().Version, now)
	if err != nil {
		t.Fatal(err)
	}
	if opened.Kind != "inquiry.plan.committed" || opened.EventCID == "" {
		t.Fatalf("invalid committed plan event: %+v", opened)
	}
	records, err := memory.Records(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != len(plan.Questions) {
		t.Fatalf("records=%d questions=%d", len(records), len(plan.Questions))
	}
	for _, record := range records {
		if record.Status != ActiveInquiryPending || record.OpenedEventCID != opened.EventCID {
			t.Fatalf("question did not remain pending with source CID: %+v", record)
		}
	}

	question := plan.Questions[0]
	mismatch := ReasoningFact{Statement: Statement{"wrong", "relation", "target"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"observation:wrong"}}
	if _, err := memory.RecordObservation(ctx, question.ID, mismatch, entity.Snapshot().Version, now.Add(time.Minute)); err == nil {
		t.Fatal("observation for another target was accepted")
	}
	observation := ReasoningFact{Statement: question.Target, Value: per.ZyrionIndeterminate, EvidenceCIDs: []string{"observation:unknown"}}
	answered, err := memory.RecordObservation(ctx, question.ID, observation, entity.Snapshot().Version, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if answered.Kind != "inquiry.answered" || answered.EventCID == "" {
		t.Fatalf("invalid answer event: %+v", answered)
	}
	if _, err := memory.RecordObservation(ctx, question.ID, observation, entity.Snapshot().Version, now.Add(3*time.Minute)); err == nil {
		t.Fatal("already answered inquiry accepted another answer")
	}

	records, err = memory.Records(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, record := range records {
		if record.Question.ID == question.ID {
			found = true
			if record.Status != ActiveInquiryAnswered || record.AnsweredEventCID != answered.EventCID || record.Observation == nil || record.Observation.Value != per.ZyrionIndeterminate {
				t.Fatalf("answer lifecycle lost indeterminate value or event provenance: %+v", record)
			}
		}
	}
	if !found {
		t.Fatal("answered inquiry disappeared")
	}

	// A new handle reconstructs the lifecycle exclusively from the committed PER head.
	recovered, err := NewPERActiveInquiryMemory(entity, store, "arkea-owner", "arkea:inquiry:append")
	if err != nil {
		t.Fatal(err)
	}
	recoveredRecords, err := recovered.Records(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(recoveredRecords) != len(records) {
		t.Fatalf("recovered records=%d want=%d", len(recoveredRecords), len(records))
	}
	recoveredEvents, err := recovered.Events(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(recoveredEvents) != 2 {
		t.Fatalf("recovered events=%d want 2", len(recoveredEvents))
	}
}

func TestPERActiveInquiryMemoryRejectsTruncatedPlanAndStaleVersion(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "active-inquiry-rejections"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	entity, err := per.NewEntity(intellectualTestConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	memory, err := NewPERActiveInquiryMemory(entity, store, "arkea-owner", "arkea:inquiry:append")
	if err != nil {
		t.Fatal(err)
	}
	hypothesis := intellectualTestHypothesis(t)
	plan, err := PlanActiveInquiries([]CompositionHypothesis{hypothesis}, []ReasoningFact{
		{Statement: Statement{"u", "owns", "v"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
		{Statement: Statement{"v", "located-in", "w"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e2"}},
	}, 8)
	if err != nil {
		t.Fatal(err)
	}
	truncated := plan
	truncated.Truncated = true
	if _, err := memory.CommitPlan(ctx, truncated, entity.Snapshot().Version, time.Now().UTC()); err == nil {
		t.Fatal("truncated plan was committed")
	}
	if _, err := memory.CommitPlan(ctx, plan, entity.Snapshot().Version+1, time.Now().UTC()); err != per.ErrStaleVersion {
		t.Fatalf("stale version error=%v", err)
	}
}


func TestPERActiveInquiryMemoryPersistsExternalEvidenceByCID(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "active-inquiry-external-evidence"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	entity, err := per.NewEntity(intellectualTestConfig(store))
	if err != nil {
		t.Fatal(err)
	}
	memory, err := NewPERActiveInquiryMemory(entity, store, "arkea-owner", "arkea:inquiry:append")
	if err != nil {
		t.Fatal(err)
	}
	hypothesis := intellectualTestHypothesis(t)
	plan, err := PlanActiveInquiries([]CompositionHypothesis{hypothesis}, []ReasoningFact{
		{Statement: Statement{"u", "owns", "v"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
		{Statement: Statement{"v", "located-in", "w"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e2"}},
	}, 8)
	if err != nil || len(plan.Questions) == 0 {
		t.Fatalf("plan questions=%d err=%v", len(plan.Questions), err)
	}
	now := time.Date(2026, 12, 15, 17, 0, 0, 0, time.UTC)
	if _, err := memory.CommitPlan(ctx, plan, entity.Snapshot().Version, now); err != nil {
		t.Fatal(err)
	}
	question := plan.Questions[0]
	payload := []byte("{\"server_id\":\"catalog\",\"invocation_id\":\"call-1\",\"text\":\"complete source payload\"}")
	fact := ReasoningFact{Statement: question.Target, Value: per.ZyrionIndeterminate}
	event, cid, err := memory.ReceiveObservationWithEvidence(
		ctx, question.ID, "mcp-observation-1", "mcp-server:catalog", fact,
		payload, entity.Snapshot().Version, now.Add(time.Minute),
	)
	if err != nil {
		t.Fatal(err)
	}
	if event.Kind != "inquiry.observation.received" || cid == "" {
		t.Fatalf("invalid committed observation: event=%+v cid=%q", event, cid)
	}
	stored, err := store.GetBlock(ctx, cid)
	if err != nil || string(stored) != string(payload) {
		t.Fatalf("source evidence block mismatch: %q err=%v", stored, err)
	}
	records, err := memory.Records(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var observed *ActiveInquiryObservation
	for _, record := range records {
		if record.Question.ID == question.ID && len(record.Observations) == 1 {
			observed = &record.Observations[0]
			break
		}
	}
	if observed == nil || observed.SourceID != "mcp-server:catalog" ||
		len(observed.Fact.EvidenceCIDs) != 1 || observed.Fact.EvidenceCIDs[0] != cid {
		t.Fatalf("source evidence reference was not committed: %+v", observed)
	}
	// A retry after a successful commit is idempotent even with the stale version.
	retry, retryCID, err := memory.ReceiveObservationWithEvidence(
		ctx, question.ID, "mcp-observation-1", "mcp-server:catalog", fact,
		payload, entity.Snapshot().Version-1, now.Add(2*time.Minute),
	)
	if err != nil || retry.EventID != event.EventID || retryCID != cid {
		t.Fatalf("external observation retry was not idempotent: event=%+v cid=%q err=%v", retry, retryCID, err)
	}
	recovered, err := NewPERActiveInquiryMemory(entity, store, "arkea-owner", "arkea:inquiry:append")
	if err != nil {
		t.Fatal(err)
	}
	recoveredRecords, err := recovered.Records(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range recoveredRecords {
		if record.Question.ID == question.ID {
			if len(record.Observations) != 1 || record.Observations[0].Fact.EvidenceCIDs[0] != cid {
				t.Fatalf("recovery lost external evidence reference: %+v", record.Observations)
			}
			return
		}
	}
	t.Fatal("inquiry disappeared after recovery")
}
