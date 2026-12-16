package mcp

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/yecharlot/PrismaTec-PER/arkea"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

type observationTestAuthenticator struct{}

func (observationTestAuthenticator) Authenticate(context.Context, string) error { return nil }

func newObservationTestInquiry(t *testing.T) (*arkea.PERActiveInquiryMemory, *per.Entity, *per.IPFSStore, arkea.InquiryQuestion) {
	t.Helper()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "mcp-observation-per"))
	if err != nil {
		t.Fatal(err)
	}
	entity, err := per.NewEntity(per.Config{
		Identity: per.Identity{
			RootCID: "root:mcp-observation-test", NodeID: "node:mcp-test", PeerID: "peer:mcp-test",
		},
		Authority:     per.NewAuthority("arkea-owner", nil),
		Authenticator: observationTestAuthenticator{},
		Persister:     store,
		Outbox:        store,
		Initial:       map[string]string{},
	})
	if err != nil {
		store.Close()
		t.Fatal(err)
	}
	memory, err := arkea.NewPERActiveInquiryMemory(entity, store, "arkea-owner", "arkea:inquiry:append")
	if err != nil {
		store.Close()
		t.Fatal(err)
	}

	facts := []arkea.ReasoningFact{
		{Statement: arkea.Statement{Subject: "The device", Predicate: "owns", Object: "sensor unit"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
		{Statement: arkea.Statement{Subject: "sensor unit", Predicate: "located-in", Object: "module A"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e2"}},
		{Statement: arkea.Statement{Subject: "The device", Predicate: "is-a", Object: "sensor"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e3"}},
		{Statement: arkea.Statement{Subject: "The controller", Predicate: "owns", Object: "control unit"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e4"}},
		{Statement: arkea.Statement{Subject: "control unit", Predicate: "located-in", Object: "module B"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e5"}},
		{Statement: arkea.Statement{Subject: "The controller", Predicate: "is-a", Object: "controller"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e6"}},
	}
	hypotheses, err := arkea.DiscoverCompositions(facts, arkea.RuleDiscoveryOptions{MinSupport: 2, MaxCandidates: 16})
	if err != nil || len(hypotheses) != 1 {
		store.Close()
		t.Fatalf("composition hypotheses=%+v err=%v", hypotheses, err)
	}
	plan, err := arkea.PlanActiveInquiries(hypotheses, facts, 8)
	if err != nil {
		store.Close()
		t.Fatal(err)
	}
	var question arkea.InquiryQuestion
	for _, candidate := range plan.Questions {
		if candidate.Target == (arkea.Statement{Subject: "The device", Predicate: "is-a", Object: "sensor"}) {
			question = candidate
			break
		}
	}
	if question.ID == "" {
		store.Close()
		t.Fatalf("expected device inquiry in plan: %+v", plan.Questions)
	}
	if _, err := memory.CommitPlan(context.Background(), plan, entity.Snapshot().Version, time.Date(2026, 12, 15, 18, 0, 0, 0, time.UTC)); err != nil {
		store.Close()
		t.Fatal(err)
	}
	return memory, entity, store, question
}

func TestPersistToolObservationCommitsSourceEvidenceThroughPER(t *testing.T) {
	memory, entity, store, question := newObservationTestInquiry(t)
	defer store.Close()
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 18, 5, 0, 0, time.UTC)
	observation := ToolObservation{
		InvocationID: "invocation-42",
		ServerID: "inventory",
		ServerName: "inventory-service",
		ToolName: "lookup",
		Content: json.RawMessage("[{\\"type\\":\\"text\\",\\"text\\":\\"The device is a sensor.\\"}]"),
		Structured: json.RawMessage("{\\"record_id\\":\\"sensor-42\\"}"),
	}
	persisted, err := PersistToolObservation(ctx, memory, question.ID, observation, "en", entity.Snapshot().Version, now)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.Event.Kind != "inquiry.observation.received" || persisted.Event.EventCID == "" || persisted.EvidenceCID == "" {
		t.Fatalf("invalid persisted MCP observation: %+v", persisted)
	}
	if len(persisted.Interpretation.Assertions) != 1 ||
		persisted.Interpretation.Assertions[0].Value != per.ZyrionIndeterminate {
		t.Fatalf("external claim must remain indeterminate: %+v", persisted.Interpretation)
	}
	raw, err := store.GetBlock(ctx, persisted.EvidenceCID)
	if err != nil {
		t.Fatal(err)
	}
	var evidence toolObservationEvidence
	if err := json.Unmarshal(raw, &evidence); err != nil {
		t.Fatal(err)
	}
	if evidence.Observation.InvocationID != observation.InvocationID ||
		evidence.Observation.ServerID != observation.ServerID ||
		evidence.Observation.ToolName != observation.ToolName ||
		evidence.Language != "en" || len(evidence.Interpretation.Assertions) != 1 {
		t.Fatalf("complete source envelope was not retained: %+v", evidence)
	}
	records, err := memory.Records(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records {
		if record.Question.ID != question.ID {
			continue
		}
		if len(record.Observations) != 1 {
			t.Fatalf("expected one persisted observation, got %+v", record.Observations)
		}
		got := record.Observations[0]
		if got.SourceID != "mcp-server:inventory" ||
			got.Fact.Statement != question.Target ||
			got.Fact.Value != per.ZyrionIndeterminate ||
			len(got.Fact.EvidenceCIDs) != 1 || got.Fact.EvidenceCIDs[0] != persisted.EvidenceCID {
			t.Fatalf("PER observation lost source, target, uncertainty or evidence: %+v", got)
		}
		retry, err := PersistToolObservation(ctx, memory, question.ID, observation, "en", entity.Snapshot().Version-1, now.Add(time.Minute))
		if err != nil || retry.Event.EventID != persisted.Event.EventID || retry.EvidenceCID != persisted.EvidenceCID {
			t.Fatalf("MCP observation retry was not idempotent: %+v err=%v", retry, err)
		}
		changed := observation
		changed.Structured = json.RawMessage("{\\"record_id\\":\\"tampered\\"}")
		if _, err := PersistToolObservation(ctx, memory, question.ID, changed, "en", entity.Snapshot().Version, now.Add(2*time.Minute)); err == nil {
			t.Fatal("same invocation identity with changed content must fail")
		}
		return
	}
	t.Fatal("inquiry disappeared after MCP observation commit")
}

func TestPersistToolObservationRejectsMismatchAndLossyInterpretation(t *testing.T) {
	memory, entity, store, question := newObservationTestInquiry(t)
	defer store.Close()
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 18, 10, 0, 0, time.UTC)
	base := ToolObservation{
		InvocationID: "invocation-mismatch",
		ServerID: "inventory",
		ServerName: "inventory-service",
		ToolName: "lookup",
		Content: json.RawMessage("[{\\"type\\":\\"text\\",\\"text\\":\\"The controller is a controller.\\"}]"),
	}
	if _, err := PersistToolObservation(ctx, memory, question.ID, base, "en", entity.Snapshot().Version, now); err == nil {
		t.Fatal("assertion unrelated to inquiry target must not be persisted")
	}
	base.InvocationID = "invocation-negative"
	base.Content = json.RawMessage("[{\\"type\\":\\"text\\",\\"text\\":\\"The device is not a sensor.\\"}]")
	if _, err := PersistToolObservation(ctx, memory, question.ID, base, "en", entity.Snapshot().Version, now); err == nil {
		t.Fatal("negative assertion must not be flattened into an ordinary reasoning fact")
	}
	base.InvocationID = "invocation-multiple"
	base.Content = json.RawMessage("[{\\"type\\":\\"text\\",\\"text\\":\\"The device is a sensor. The controller is a controller.\\"}]")
	if _, err := PersistToolObservation(ctx, memory, question.ID, base, "en", entity.Snapshot().Version, now); err == nil {
		t.Fatal("multiple assertions must not be silently reduced to one inquiry observation")
	}
	records, err := memory.Records(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records {
		if record.Question.ID == question.ID && len(record.Observations) != 0 {
			t.Fatalf("rejected MCP results changed inquiry state: %+v", record.Observations)
		}
	}
}
