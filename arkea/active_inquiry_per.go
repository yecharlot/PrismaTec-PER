package arkea

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const (
	activeInquiryStateKey      = "arkea.active.inquiries.v1"
	activeInquirySchema        = 1
	maxActiveInquiryEvents     = 8192
	maxActiveInquiryEventBytes = 8 << 20
)

type ActiveInquiryStatus string

const (
	ActiveInquiryPending  ActiveInquiryStatus = "pending"
	ActiveInquiryAnswered ActiveInquiryStatus = "answered"
)

type ActiveInquiryRecord struct {
	Question         InquiryQuestion     `json:"question"`
	PlanID           string              `json:"plan_id"`
	Status           ActiveInquiryStatus `json:"status"`
	OpenedEventID    string              `json:"opened_event_id"`
	OpenedEventCID   string              `json:"opened_event_cid"`
	AnsweredEventID  string              `json:"answered_event_id,omitempty"`
	AnsweredEventCID string              `json:"answered_event_cid,omitempty"`
	Observation      *ReasoningFact      `json:"observation,omitempty"`
}

type ActiveInquiryEvent struct {
	EventID          string            `json:"event_id"`
	EventCID         string            `json:"-"`
	PreviousEventID  string            `json:"previous_event_id,omitempty"`
	PreviousEventCID string            `json:"previous_event_cid,omitempty"`
	RootCID          per.RootCID       `json:"root_cid"`
	Sequence         uint64            `json:"sequence"`
	Kind             string            `json:"kind"`
	OccurredAt       time.Time         `json:"occurred_at"`
	PlanID           string            `json:"plan_id,omitempty"`
	Questions        []InquiryQuestion `json:"questions,omitempty"`
	QuestionID       string            `json:"question_id,omitempty"`
	Observation      *ReasoningFact    `json:"observation,omitempty"`
}

type activeInquiryManifest struct {
	SchemaVersion int    `json:"schema_version"`
	HeadCID       string `json:"head_cid,omitempty"`
	EventCount    int    `json:"event_count"`
}

type PERActiveInquiryMemory struct {
	mu         sync.Mutex
	entity     *per.Entity
	store      *per.IPFSStore
	actorID    string
	capability string
}

type activeInquiryOperation struct{ payload string }

func (o activeInquiryOperation) Apply(state *per.MutableState) error {
	state.Set(activeInquiryStateKey, o.payload)
	return nil
}

func NewPERActiveInquiryMemory(entity *per.Entity, store *per.IPFSStore, actorID, capability string) (*PERActiveInquiryMemory, error) {
	if entity == nil || entity.Identity().RootCID == "" || store == nil || actorID == "" || capability == "" {
		return nil, fmt.Errorf("arkea: active inquiry memory requires PER entity, content store, actor, and capability")
	}
	return &PERActiveInquiryMemory{entity: entity, store: store, actorID: actorID, capability: capability}, nil
}

func activeInquiryEventID(event ActiveInquiryEvent) (string, error) {
	event.EventID, event.EventCID = "", ""
	payload, err := json.Marshal(event)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(payload)
	return "arkea-inquiry:sha256:" + hex.EncodeToString(sum[:]), nil
}

func validateActiveInquiryQuestion(question InquiryQuestion) error {
	if question.ID == "" || (question.Mode != InquiryTestPrediction && question.Mode != InquirySeekCounterexample) {
		return fmt.Errorf("arkea: invalid active inquiry identity or mode")
	}
	if question.Target.Subject == "" || question.Target.Predicate == "" || question.Target.Object == "" {
		return fmt.Errorf("arkea: active inquiry target is incomplete")
	}
	if len(question.Paths) == 0 || len(question.Paths) > 4096 {
		return fmt.Errorf("arkea: active inquiry requires 1..4096 supporting paths")
	}
	for i, path := range question.Paths {
		if path.HypothesisID == "" || len(path.Premises) != 2 {
			return fmt.Errorf("arkea: active inquiry path %d is invalid", i)
		}
		for j, fact := range path.Premises {
			if err := validateFact(fact); err != nil {
				return fmt.Errorf("arkea: active inquiry path %d premise %d: %w", i, j, err)
			}
		}
	}
	expected := activeInquiryDigest(struct {
		Mode   InquiryMode   `json:"mode"`
		Target Statement     `json:"target"`
		Paths  []InquiryPath `json:"paths"`
	}{question.Mode, question.Target, question.Paths})
	if question.ID != expected {
		return fmt.Errorf("arkea: active inquiry ID does not match its content")
	}
	return validateEvidence(question.EvidenceCIDs)
}

func (m *PERActiveInquiryMemory) read(ctx context.Context) (activeInquiryManifest, []ActiveInquiryEvent, map[string]ActiveInquiryRecord, uint64, error) {
	snapshot := m.entity.Snapshot()
	raw, ok := snapshot.Value(activeInquiryStateKey)
	if !ok {
		return activeInquiryManifest{SchemaVersion: activeInquirySchema}, nil, map[string]ActiveInquiryRecord{}, snapshot.Version, nil
	}
	var manifest activeInquiryManifest
	if err := json.Unmarshal([]byte(raw), &manifest); err != nil {
		return manifest, nil, nil, 0, fmt.Errorf("arkea: decode active inquiry manifest: %w", err)
	}
	if manifest.SchemaVersion != activeInquirySchema || manifest.EventCount < 0 || manifest.EventCount > maxActiveInquiryEvents || (manifest.EventCount == 0) != (manifest.HeadCID == "") {
		return manifest, nil, nil, 0, fmt.Errorf("arkea: corrupt active inquiry manifest")
	}
	reversed := make([]ActiveInquiryEvent, 0, manifest.EventCount)
	seen := make(map[string]struct{}, manifest.EventCount)
	for cid := manifest.HeadCID; cid != ""; {
		if len(reversed) >= manifest.EventCount {
			return manifest, nil, nil, 0, fmt.Errorf("arkea: active inquiry chain exceeds manifest count")
		}
		if _, ok := seen[cid]; ok {
			return manifest, nil, nil, 0, fmt.Errorf("arkea: active inquiry chain cycle")
		}
		seen[cid] = struct{}{}
		payload, err := m.store.GetBlock(ctx, cid)
		if err != nil {
			return manifest, nil, nil, 0, err
		}
		if len(payload) > maxActiveInquiryEventBytes {
			return manifest, nil, nil, 0, fmt.Errorf("arkea: active inquiry event exceeds size limit")
		}
		actual, err := per.ContentCID(payload)
		if err != nil || actual != cid {
			return manifest, nil, nil, 0, fmt.Errorf("arkea: active inquiry event CID mismatch")
		}
		var event ActiveInquiryEvent
		if err := json.Unmarshal(payload, &event); err != nil {
			return manifest, nil, nil, 0, err
		}
		event.EventCID = cid
		expected, err := activeInquiryEventID(event)
		if err != nil || expected != event.EventID || event.RootCID != m.entity.Identity().RootCID || event.Sequence == 0 || event.OccurredAt.IsZero() {
			return manifest, nil, nil, 0, fmt.Errorf("arkea: invalid active inquiry event %s", cid)
		}
		reversed = append(reversed, event)
		cid = event.PreviousEventCID
	}
	if len(reversed) != manifest.EventCount {
		return manifest, nil, nil, 0, fmt.Errorf("arkea: active inquiry event count mismatch")
	}
	events := make([]ActiveInquiryEvent, len(reversed))
	for i := range reversed {
		events[len(reversed)-1-i] = reversed[i]
	}
	records := make(map[string]ActiveInquiryRecord)
	plans := make(map[string]struct{})
	previousCID, previousID := "", ""
	for i := range events {
		e := &events[i]
		if e.Sequence != uint64(i+1) || e.PreviousEventCID != previousCID || e.PreviousEventID != previousID {
			return manifest, nil, nil, 0, fmt.Errorf("arkea: broken active inquiry event linkage")
		}
		switch e.Kind {
		case "inquiry.plan.committed":
			if e.PlanID == "" || len(e.Questions) == 0 || len(e.Questions) > 256 || e.QuestionID != "" || e.Observation != nil {
				return manifest, nil, nil, 0, fmt.Errorf("arkea: invalid committed inquiry plan")
			}
			if _, exists := plans[e.PlanID]; exists {
				return manifest, nil, nil, 0, fmt.Errorf("arkea: duplicate committed inquiry plan")
			}
			plans[e.PlanID] = struct{}{}
			seenQuestions := map[string]struct{}{}
			for _, q := range e.Questions {
				if err := validateActiveInquiryQuestion(q); err != nil {
					return manifest, nil, nil, 0, err
				}
				if _, exists := seenQuestions[q.ID]; exists {
					return manifest, nil, nil, 0, fmt.Errorf("arkea: duplicate question in plan")
				}
				if _, exists := records[q.ID]; exists {
					return manifest, nil, nil, 0, fmt.Errorf("arkea: inquiry question already committed")
				}
				seenQuestions[q.ID] = struct{}{}
				records[q.ID] = ActiveInquiryRecord{Question: q, PlanID: e.PlanID, Status: ActiveInquiryPending, OpenedEventID: e.EventID, OpenedEventCID: e.EventCID}
			}
		case "inquiry.answered":
			record, exists := records[e.QuestionID]
			if !exists || record.Status != ActiveInquiryPending || e.PlanID != "" || len(e.Questions) != 0 || e.Observation == nil {
				return manifest, nil, nil, 0, fmt.Errorf("arkea: invalid inquiry answer transition")
			}
			if err := validateFact(*e.Observation); err != nil {
				return manifest, nil, nil, 0, err
			}
			if e.Observation.Statement != record.Question.Target {
				return manifest, nil, nil, 0, fmt.Errorf("arkea: inquiry answer does not match question target")
			}
			record.Status = ActiveInquiryAnswered
			record.AnsweredEventID = e.EventID
			record.AnsweredEventCID = e.EventCID
			observation := cloneFact(*e.Observation)
			record.Observation = &observation
			records[e.QuestionID] = record
		default:
			return manifest, nil, nil, 0, fmt.Errorf("arkea: unknown active inquiry event kind %q", e.Kind)
		}
		previousCID, previousID = e.EventCID, e.EventID
	}
	return manifest, events, records, snapshot.Version, nil
}

func (m *PERActiveInquiryMemory) append(ctx context.Context, manifest activeInquiryManifest, events []ActiveInquiryEvent, version uint64, event ActiveInquiryEvent) (ActiveInquiryEvent, error) {
	if len(events) >= maxActiveInquiryEvents {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: active inquiry event capacity reached")
	}
	event.RootCID = m.entity.Identity().RootCID
	event.Sequence = uint64(len(events) + 1)
	event.OccurredAt = event.OccurredAt.UTC()
	if len(events) > 0 {
		last := events[len(events)-1]
		event.PreviousEventCID = last.EventCID
		event.PreviousEventID = last.EventID
	}
	id, err := activeInquiryEventID(event)
	if err != nil {
		return ActiveInquiryEvent{}, err
	}
	event.EventID = id
	payload, err := json.Marshal(event)
	if err != nil {
		return ActiveInquiryEvent{}, err
	}
	if len(payload) > maxActiveInquiryEventBytes {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: active inquiry event exceeds size limit")
	}
	cid, err := m.store.PutBlock(ctx, payload)
	if err != nil {
		return ActiveInquiryEvent{}, err
	}
	event.EventCID = cid
	manifest.HeadCID = cid
	manifest.EventCount++
	encoded, err := json.Marshal(manifest)
	if err != nil {
		return ActiveInquiryEvent{}, err
	}
	_, err = m.entity.RequestTransition(ctx, per.TransitionRequest{ID: "arkea-inquiry-" + event.EventID, ActorID: m.actorID, Capability: m.capability, ExpectedVersion: version, Operation: activeInquiryOperation{payload: string(encoded)}})
	if err != nil {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: PER rejected inquiry transition (event block remains unreferenced): %w", err)
	}
	return event, nil
}

// CommitPlan makes a bounded inquiry plan durable as pending questions. It does
// not perform observations or grant an observer authority to alter PER state.
func (m *PERActiveInquiryMemory) CommitPlan(ctx context.Context, plan ActiveInquiryPlan, expectedVersion uint64, now time.Time) (ActiveInquiryEvent, error) {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil || now.IsZero() || plan.ID == "" || len(plan.Questions) == 0 || len(plan.Questions) > 256 || plan.Truncated {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: invalid or truncated active inquiry plan")
	}
	for _, q := range plan.Questions {
		if err := validateActiveInquiryQuestion(q); err != nil {
			return ActiveInquiryEvent{}, err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	manifest, events, records, version, err := m.read(ctx)
	if err != nil {
		return ActiveInquiryEvent{}, err
	}
	if version != expectedVersion {
		return ActiveInquiryEvent{}, per.ErrStaleVersion
	}
	for _, q := range plan.Questions {
		if _, exists := records[q.ID]; exists {
			return ActiveInquiryEvent{}, fmt.Errorf("arkea: inquiry question %q already committed", q.ID)
		}
	}
	questions := append([]InquiryQuestion(nil), plan.Questions...)
	return m.append(ctx, manifest, events, version, ActiveInquiryEvent{Kind: "inquiry.plan.committed", OccurredAt: now, PlanID: plan.ID, Questions: questions})
}

// RecordObservation closes one pending question with a True, False, or
// Indeterminate observation. Indeterminate is preserved, never coerced to False.
func (m *PERActiveInquiryMemory) RecordObservation(ctx context.Context, questionID string, observation ReasoningFact, expectedVersion uint64, now time.Time) (ActiveInquiryEvent, error) {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil || questionID == "" || now.IsZero() {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: invalid active inquiry observation")
	}
	if err := validateFact(observation); err != nil {
		return ActiveInquiryEvent{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	manifest, events, records, version, err := m.read(ctx)
	if err != nil {
		return ActiveInquiryEvent{}, err
	}
	if version != expectedVersion {
		return ActiveInquiryEvent{}, per.ErrStaleVersion
	}
	record, ok := records[questionID]
	if !ok || record.Status != ActiveInquiryPending {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: inquiry is absent or no longer pending")
	}
	if observation.Statement != record.Question.Target {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: observation target differs from inquiry target")
	}
	copy := cloneFact(observation)
	return m.append(ctx, manifest, events, version, ActiveInquiryEvent{Kind: "inquiry.answered", OccurredAt: now, QuestionID: questionID, Observation: &copy})
}

// Records returns the validated current inquiry lifecycle, ordered by question ID.
func (m *PERActiveInquiryMemory) Records(ctx context.Context) ([]ActiveInquiryRecord, error) {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil {
		return nil, fmt.Errorf("arkea: active inquiry memory unavailable")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, _, records, _, err := m.read(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]ActiveInquiryRecord, 0, len(records))
	for _, record := range records {
		copy := record
		copy.Question.Paths = append([]InquiryPath(nil), record.Question.Paths...)
		copy.Question.EvidenceCIDs = append([]string(nil), record.Question.EvidenceCIDs...)
		if record.Observation != nil {
			observation := cloneFact(*record.Observation)
			copy.Observation = &observation
		}
		result = append(result, copy)
	}
	sortActiveInquiryRecords(result)
	return result, nil
}

func sortActiveInquiryRecords(records []ActiveInquiryRecord) {
	for i := 1; i < len(records); i++ {
		for j := i; j > 0 && records[j].Question.ID < records[j-1].Question.ID; j-- {
			records[j], records[j-1] = records[j-1], records[j]
		}
	}
}

// Events returns the fully validated immutable inquiry event history.
func (m *PERActiveInquiryMemory) Events(ctx context.Context) ([]ActiveInquiryEvent, error) {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil {
		return nil, fmt.Errorf("arkea: active inquiry memory unavailable")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, events, _, _, err := m.read(ctx)
	return events, err
}
++ arkea/active_inquiry_per_test.go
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