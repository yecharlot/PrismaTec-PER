package arkea

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const (
	activeInquiryStateKey         = "arkea.active.inquiries.v1"
	activeInquirySchema           = 1
	maxActiveInquiryEvents        = 8192
	maxActiveInquiryEventBytes    = 8 << 20
	maxObservationsPerInquiry     = 256
	maxEvaluationsPerObservation  = 64
	maxInquiryEvaluationEvidence  = 256
	maxInquiryEvaluationRationale = 4096
	maxInquiryDispositionReason   = 4096
)

type ActiveInquiryStatus string

const (
	ActiveInquiryPending   ActiveInquiryStatus = "pending"
	ActiveInquiryAnswered  ActiveInquiryStatus = "answered" // legacy single-answer lifecycle
	ActiveInquiryClosed    ActiveInquiryStatus = "closed"
	ActiveInquiryCancelled ActiveInquiryStatus = "cancelled"
	ActiveInquiryExpired   ActiveInquiryStatus = "expired"
)

func (s ActiveInquiryStatus) IsDisposition() bool {
	return s == ActiveInquiryClosed || s == ActiveInquiryCancelled || s == ActiveInquiryExpired
}

type ActiveInquiryEvaluation struct {
	ID           string          `json:"id"`
	AssessorID   string          `json:"assessor_id"`
	Value        per.ZyrionValue `json:"value"`
	Rationale    string          `json:"rationale"`
	EvidenceCIDs []string        `json:"evidence_cids,omitempty"`
	EventID      string          `json:"event_id"`
	EventCID     string          `json:"event_cid"`
}

type InquiryValidationDimension string

const (
	InquiryValidationInternal   InquiryValidationDimension = "internal"
	InquiryValidationRelational InquiryValidationDimension = "relational"
	InquiryValidationExternal   InquiryValidationDimension = "external"
)

func (d InquiryValidationDimension) Valid() bool {
	return d == InquiryValidationInternal || d == InquiryValidationRelational || d == InquiryValidationExternal
}

type ActiveInquiryPerspectiveEvaluation struct {
	ID           string                     `json:"id"`
	Dimension    InquiryValidationDimension `json:"dimension"`
	AssessorID   string                     `json:"assessor_id"`
	Value        per.ZyrionValue            `json:"value"`
	Rationale    string                     `json:"rationale"`
	EvidenceCIDs []string                   `json:"evidence_cids,omitempty"`
	EventID      string                     `json:"event_id"`
	EventCID     string                     `json:"event_cid"`
}

type ActiveInquiryConsumption struct {
	ReassessmentEventID  string   `json:"reassessment_event_id"`
	ReassessmentEventCID string   `json:"reassessment_event_cid"`
	HypothesisID         string   `json:"hypothesis_id"`
	HypothesisRevision   uint64   `json:"hypothesis_revision"`
	AssessmentIDs        []string `json:"assessment_ids,omitempty"`
	EventID              string   `json:"event_id"`
	EventCID             string   `json:"event_cid"`
}

type ActiveInquiryObservation struct {
	ID                     string                               `json:"id"`
	SourceID               string                               `json:"source_id"`
	Fact                   ReasoningFact                        `json:"fact"`
	EventID                string                               `json:"event_id"`
	EventCID               string                               `json:"event_cid"`
	Assessments            []ActiveInquiryEvaluation            `json:"assessments,omitempty"`
	ProvenanceAssessments  []ActiveInquiryEvaluation            `json:"provenance_assessments,omitempty"`
	PerspectiveAssessments []ActiveInquiryPerspectiveEvaluation `json:"perspective_assessments,omitempty"`
	Consumptions           []ActiveInquiryConsumption           `json:"consumptions,omitempty"`
}

type ActiveInquiryRecord struct {
	Question            InquiryQuestion            `json:"question"`
	PlanID              string                     `json:"plan_id"`
	Status              ActiveInquiryStatus        `json:"status"`
	OpenedEventID       string                     `json:"opened_event_id"`
	OpenedEventCID      string                     `json:"opened_event_cid"`
	AnsweredEventID     string                     `json:"answered_event_id,omitempty"`
	AnsweredEventCID    string                     `json:"answered_event_cid,omitempty"`
	DispositionEventID  string                     `json:"disposition_event_id,omitempty"`
	DispositionEventCID string                     `json:"disposition_event_cid,omitempty"`
	DispositionReason   string                     `json:"disposition_reason,omitempty"`
	Observation         *ReasoningFact             `json:"observation,omitempty"`
	Observations        []ActiveInquiryObservation `json:"observations,omitempty"`
}

type ActiveInquiryEvent struct {
	EventID              string                     `json:"event_id"`
	EventCID             string                     `json:"-"`
	PreviousEventID      string                     `json:"previous_event_id,omitempty"`
	PreviousEventCID     string                     `json:"previous_event_cid,omitempty"`
	RootCID              per.RootCID                `json:"root_cid"`
	SchemaVersion        int                        `json:"schema_version,omitempty"`
	Sequence             uint64                     `json:"sequence"`
	Kind                 string                     `json:"kind"`
	OccurredAt           time.Time                  `json:"occurred_at"`
	PlanID               string                     `json:"plan_id,omitempty"`
	Questions            []InquiryQuestion          `json:"questions,omitempty"`
	QuestionID           string                     `json:"question_id,omitempty"`
	ObservationID        string                     `json:"observation_id,omitempty"`
	SourceID             string                     `json:"source_id,omitempty"`
	Observation          *ReasoningFact             `json:"observation,omitempty"`
	EvaluationID         string                     `json:"evaluation_id,omitempty"`
	EvaluationDimension  InquiryValidationDimension `json:"evaluation_dimension,omitempty"`
	AssessorID           string                     `json:"assessor_id,omitempty"`
	EvaluationValue      per.ZyrionValue            `json:"evaluation_value,omitempty"`
	Rationale            string                     `json:"rationale,omitempty"`
	EvidenceCIDs         []string                   `json:"evidence_cids,omitempty"`
	ReassessmentEventID  string                     `json:"reassessment_event_id,omitempty"`
	ReassessmentEventCID string                     `json:"reassessment_event_cid,omitempty"`
	HypothesisID         string                     `json:"hypothesis_id,omitempty"`
	HypothesisRevision   uint64                     `json:"hypothesis_revision,omitempty"`
	AssessmentIDs        []string                   `json:"assessment_ids,omitempty"`
	DispositionStatus    ActiveInquiryStatus        `json:"disposition_status,omitempty"`
	DispositionReason    string                     `json:"disposition_reason,omitempty"`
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
		if err != nil || expected != event.EventID || event.RootCID != m.entity.Identity().RootCID ||
			(event.SchemaVersion != 0 && event.SchemaVersion != activeInquirySchema) ||
			event.Sequence == 0 || event.OccurredAt.IsZero() {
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
		case "inquiry.observation.received":
			record, exists := records[e.QuestionID]
			if !exists || record.Status != ActiveInquiryPending || e.PlanID != "" || len(e.Questions) != 0 ||
				e.Observation == nil || e.ObservationID == "" || e.SourceID == "" {
				return manifest, nil, nil, 0, fmt.Errorf("arkea: invalid inquiry observation receipt")
			}
			if err := validateFact(*e.Observation); err != nil {
				return manifest, nil, nil, 0, err
			}
			if e.Observation.Statement != record.Question.Target {
				return manifest, nil, nil, 0, fmt.Errorf("arkea: inquiry observation does not match question target")
			}
			if len(record.Observations) >= maxObservationsPerInquiry {
				return manifest, nil, nil, 0, fmt.Errorf("arkea: inquiry observation capacity reached")
			}
			for _, prior := range record.Observations {
				if prior.ID == e.ObservationID {
					return manifest, nil, nil, 0, fmt.Errorf("arkea: duplicate inquiry observation identity in event history")
				}
			}
			record.Observations = append(record.Observations, ActiveInquiryObservation{
				ID: e.ObservationID, SourceID: e.SourceID, Fact: cloneFact(*e.Observation),
				EventID: e.EventID, EventCID: e.EventCID,
			})
			records[e.QuestionID] = record
		case "inquiry.observation.assessed", "inquiry.provenance.assessed", "inquiry.observation.perspective.assessed":
			record, exists := records[e.QuestionID]
			if !exists || record.Status != ActiveInquiryPending || e.PlanID != "" ||
				len(e.Questions) != 0 || e.Observation != nil || e.ObservationID == "" ||
				e.EvaluationID == "" || e.AssessorID == "" || !e.EvaluationValue.Valid() ||
				e.Rationale == "" || len(e.Rationale) > maxInquiryEvaluationRationale ||
				len(e.EvidenceCIDs) > maxInquiryEvaluationEvidence {
				return manifest, nil, nil, 0, fmt.Errorf("arkea: invalid inquiry evaluation event")
			}
			for _, cid := range e.EvidenceCIDs {
				if strings.TrimSpace(cid) == "" {
					return manifest, nil, nil, 0, fmt.Errorf("arkea: inquiry evaluation contains empty evidence reference")
				}
			}
			observationIndex := -1
			for index := range record.Observations {
				if record.Observations[index].ID == e.ObservationID {
					observationIndex = index
					break
				}
			}
			if observationIndex < 0 {
				return manifest, nil, nil, 0, fmt.Errorf("arkea: evaluation references unknown observation")
			}
			observation := &record.Observations[observationIndex]
			if e.Kind == "inquiry.observation.perspective.assessed" {
				if !e.EvaluationDimension.Valid() {
					return manifest, nil, nil, 0, fmt.Errorf("arkea: invalid inquiry validation dimension")
				}
				priorCount := 0
				for _, prior := range observation.PerspectiveAssessments {
					if prior.Dimension == e.EvaluationDimension {
						priorCount++
						if prior.ID == e.EvaluationID {
							return manifest, nil, nil, 0, fmt.Errorf("arkea: duplicate perspective evaluation identity in event history")
						}
					}
				}
				if priorCount >= maxEvaluationsPerObservation {
					return manifest, nil, nil, 0, fmt.Errorf("arkea: inquiry perspective evaluation capacity reached")
				}
				observation.PerspectiveAssessments = append(observation.PerspectiveAssessments, ActiveInquiryPerspectiveEvaluation{
					ID: e.EvaluationID, Dimension: e.EvaluationDimension, AssessorID: e.AssessorID,
					Value: e.EvaluationValue, Rationale: e.Rationale,
					EvidenceCIDs: append([]string(nil), e.EvidenceCIDs...), EventID: e.EventID, EventCID: e.EventCID,
				})
				records[e.QuestionID] = record
				break
			}
			evaluation := ActiveInquiryEvaluation{
				ID: e.EvaluationID, AssessorID: e.AssessorID, Value: e.EvaluationValue,
				Rationale: e.Rationale, EvidenceCIDs: append([]string(nil), e.EvidenceCIDs...),
				EventID: e.EventID, EventCID: e.EventCID,
			}
			target := &observation.Assessments
			if e.Kind == "inquiry.provenance.assessed" {
				target = &observation.ProvenanceAssessments
			}
			if len(*target) >= maxEvaluationsPerObservation {
				return manifest, nil, nil, 0, fmt.Errorf("arkea: inquiry evaluation capacity reached")
			}
			for _, prior := range *target {
				if prior.ID == evaluation.ID {
					return manifest, nil, nil, 0, fmt.Errorf("arkea: duplicate inquiry evaluation identity in event history")
				}
			}
			*target = append(*target, evaluation)
			records[e.QuestionID] = record
		case "inquiry.observation.consumed":
			record, exists := records[e.QuestionID]
			if !exists || record.Status != ActiveInquiryPending || e.PlanID != "" ||
				len(e.Questions) != 0 || e.Observation != nil || e.ObservationID == "" ||
				e.ReassessmentEventID == "" || e.ReassessmentEventCID == "" ||
				e.HypothesisID == "" || e.HypothesisRevision == 0 {
				return manifest, nil, nil, 0, fmt.Errorf("arkea: invalid inquiry observation consumption")
			}
			observationIndex := -1
			for index := range record.Observations {
				if record.Observations[index].ID == e.ObservationID {
					observationIndex = index
					break
				}
			}
			if observationIndex < 0 {
				return manifest, nil, nil, 0, fmt.Errorf("arkea: consumption references unknown observation")
			}
			observation := &record.Observations[observationIndex]
			if !validConsumedAssessmentSet(observation, e.AssessmentIDs) {
				return manifest, nil, nil, 0, fmt.Errorf("arkea: consumption assessment references are incomplete or invalid")
			}
			for _, prior := range observation.Consumptions {
				if prior.ReassessmentEventID == e.ReassessmentEventID {
					return manifest, nil, nil, 0, fmt.Errorf("arkea: observation consumed twice by the same reassessment")
				}
			}
			observation.Consumptions = append(observation.Consumptions, ActiveInquiryConsumption{
				ReassessmentEventID: e.ReassessmentEventID, ReassessmentEventCID: e.ReassessmentEventCID,
				HypothesisID: e.HypothesisID, HypothesisRevision: e.HypothesisRevision,
				AssessmentIDs: append([]string(nil), e.AssessmentIDs...), EventID: e.EventID, EventCID: e.EventCID,
			})
			records[e.QuestionID] = record
		case "inquiry.dispositioned":
			record, exists := records[e.QuestionID]
			if !exists || record.Status != ActiveInquiryPending || !e.DispositionStatus.IsDisposition() ||
				strings.TrimSpace(e.DispositionReason) == "" || len(e.DispositionReason) > maxInquiryDispositionReason ||
				e.PlanID != "" || len(e.Questions) != 0 || e.Observation != nil ||
				e.ObservationID != "" || e.EvaluationID != "" || e.AssessorID != "" ||
				e.ReassessmentEventID != "" || e.HypothesisID != "" || e.HypothesisRevision != 0 ||
				len(e.AssessmentIDs) != 0 || len(e.EvidenceCIDs) != 0 {
				return manifest, nil, nil, 0, fmt.Errorf("arkea: invalid inquiry disposition event")
			}
			record.Status = e.DispositionStatus
			record.DispositionEventID = e.EventID
			record.DispositionEventCID = e.EventCID
			record.DispositionReason = e.DispositionReason
			records[e.QuestionID] = record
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
			record.Observations = append(record.Observations, ActiveInquiryObservation{
				ID: "legacy:" + e.EventID, SourceID: "legacy", Fact: observation,
				EventID: e.EventID, EventCID: e.EventCID,
			})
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
	event.SchemaVersion = activeInquirySchema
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
		copy.Observations = make([]ActiveInquiryObservation, len(record.Observations))
		for i, observation := range record.Observations {
			copy.Observations[i] = observation
			copy.Observations[i].Fact = cloneFact(observation.Fact)
			copy.Observations[i].Assessments = cloneActiveInquiryEvaluations(observation.Assessments)
			copy.Observations[i].ProvenanceAssessments = cloneActiveInquiryEvaluations(observation.ProvenanceAssessments)
			copy.Observations[i].PerspectiveAssessments = cloneActiveInquiryPerspectiveEvaluations(observation.PerspectiveAssessments)
			copy.Observations[i].Consumptions = cloneActiveInquiryConsumptions(observation.Consumptions)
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

// ReceiveObservation appends one independently identified observation without
// closing the inquiry. SourceID is a declared source label, not proof of
// identity, authenticity, independence, or truth. Re-delivery is idempotent
// only when both identity and canonical content match exactly.
func (m *PERActiveInquiryMemory) ReceiveObservation(
	ctx context.Context,
	questionID, observationID, sourceID string,
	observation ReasoningFact,
	expectedVersion uint64,
	now time.Time,
) (ActiveInquiryEvent, error) {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil ||
		questionID == "" || observationID == "" || sourceID == "" || now.IsZero() {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: invalid active inquiry observation receipt")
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
	record, ok := records[questionID]
	if !ok || record.Status != ActiveInquiryPending {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: inquiry is absent or not open for observations")
	}
	if observation.Statement != record.Question.Target {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: observation target differs from inquiry target")
	}
	for _, prior := range record.Observations {
		if prior.ID != observationID {
			continue
		}
		if prior.SourceID != sourceID {
			return ActiveInquiryEvent{}, fmt.Errorf("arkea: observation identity reused by a different declared source")
		}
		equal, compareErr := sameJSON(prior.Fact, observation)
		if compareErr != nil {
			return ActiveInquiryEvent{}, compareErr
		}
		if !equal {
			return ActiveInquiryEvent{}, fmt.Errorf("arkea: observation identity reused with different content")
		}
		for _, event := range events {
			if event.EventID == prior.EventID {
				return event, nil
			}
		}
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: committed observation event is missing from validated history")
	}
	// Resolve an already committed delivery before enforcing the caller's
	// expected version. This makes retries safe when the first commit succeeded
	// but its acknowledgement was lost.
	if version != expectedVersion {
		return ActiveInquiryEvent{}, per.ErrStaleVersion
	}
	if len(record.Observations) >= maxObservationsPerInquiry {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: inquiry observation capacity reached")
	}
	copy := cloneFact(observation)
	return m.append(ctx, manifest, events, version, ActiveInquiryEvent{
		Kind: "inquiry.observation.received", OccurredAt: now,
		QuestionID: questionID, ObservationID: observationID, SourceID: sourceID,
		Observation: &copy,
	})
}

// ReceiveObservationWithEvidence stores the complete source payload as a
// content-addressed block before committing its CID in the inquiry event.
// A failed PER transition may leave an unreferenced block, never committed state.
func (m *PERActiveInquiryMemory) ReceiveObservationWithEvidence(
	ctx context.Context,
	questionID, observationID, sourceID string,
	observation ReasoningFact,
	evidence []byte,
	expectedVersion uint64,
	now time.Time,
) (ActiveInquiryEvent, string, error) {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil ||
		questionID == "" || observationID == "" || sourceID == "" || now.IsZero() {
		return ActiveInquiryEvent{}, "", fmt.Errorf("arkea: invalid external observation receipt")
	}
	if len(evidence) == 0 || len(evidence) > 128<<10 {
		return ActiveInquiryEvent{}, "", fmt.Errorf("arkea: external observation evidence must contain 1..131072 bytes")
	}
	if err := validateFact(observation); err != nil {
		return ActiveInquiryEvent{}, "", err
	}
	cid, err := m.store.PutBlock(ctx, evidence)
	if err != nil {
		return ActiveInquiryEvent{}, "", fmt.Errorf("arkea: persist external observation evidence: %w", err)
	}
	observation = cloneFact(observation)
	observation.EvidenceCIDs = uniqueSorted(append(observation.EvidenceCIDs, cid))
	event, err := m.ReceiveObservation(ctx, questionID, observationID, sourceID, observation, expectedVersion, now)
	if err != nil {
		return ActiveInquiryEvent{}, cid, err
	}
	return event, cid, nil
}

func cloneActiveInquiryEvaluations(values []ActiveInquiryEvaluation) []ActiveInquiryEvaluation {
	cloned := make([]ActiveInquiryEvaluation, len(values))
	for i, value := range values {
		cloned[i] = value
		cloned[i].EvidenceCIDs = append([]string(nil), value.EvidenceCIDs...)
	}
	return cloned
}

// AssessObservation records a semantic assessment. It does not rewrite the
// received fact and does not assert that the declared source is authentic.
func (m *PERActiveInquiryMemory) AssessObservation(
	ctx context.Context, questionID, observationID, evaluationID, assessorID string,
	value per.ZyrionValue, rationale string, evidenceCIDs []string,
	expectedVersion uint64, now time.Time,
) (ActiveInquiryEvent, error) {
	return m.recordEvaluation(ctx, "inquiry.observation.assessed", questionID, observationID,
		evaluationID, assessorID, value, rationale, evidenceCIDs, expectedVersion, now)
}

// AssessObservationProvenance records an independent assessment of origin,
// custody, signatures, or other provenance evidence. It is not semantic truth.
func (m *PERActiveInquiryMemory) AssessObservationProvenance(
	ctx context.Context, questionID, observationID, evaluationID, assessorID string,
	value per.ZyrionValue, rationale string, evidenceCIDs []string,
	expectedVersion uint64, now time.Time,
) (ActiveInquiryEvent, error) {
	return m.recordEvaluation(ctx, "inquiry.provenance.assessed", questionID, observationID,
		evaluationID, assessorID, value, rationale, evidenceCIDs, expectedVersion, now)
}

func (m *PERActiveInquiryMemory) recordEvaluation(
	ctx context.Context, kind, questionID, observationID, evaluationID, assessorID string,
	value per.ZyrionValue, rationale string, evidenceCIDs []string,
	expectedVersion uint64, now time.Time,
) (ActiveInquiryEvent, error) {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil ||
		(kind != "inquiry.observation.assessed" && kind != "inquiry.provenance.assessed") ||
		questionID == "" || observationID == "" || evaluationID == "" || assessorID == "" ||
		!value.Valid() || strings.TrimSpace(rationale) == "" ||
		len(rationale) > maxInquiryEvaluationRationale ||
		len(evidenceCIDs) > maxInquiryEvaluationEvidence || now.IsZero() {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: invalid inquiry evaluation")
	}
	for _, cid := range evidenceCIDs {
		if strings.TrimSpace(cid) == "" {
			return ActiveInquiryEvent{}, fmt.Errorf("arkea: inquiry evaluation contains empty evidence reference")
		}
	}
	evidence := uniqueSorted(append([]string(nil), evidenceCIDs...))
	m.mu.Lock()
	defer m.mu.Unlock()
	manifest, events, records, version, err := m.read(ctx)
	if err != nil {
		return ActiveInquiryEvent{}, err
	}
	record, ok := records[questionID]
	if !ok || record.Status != ActiveInquiryPending {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: inquiry is absent or not open for evaluation")
	}
	var priorEvaluations []ActiveInquiryEvaluation
	observationFound := false
	for _, observation := range record.Observations {
		if observation.ID != observationID {
			continue
		}
		observationFound = true
		priorEvaluations = observation.Assessments
		if kind == "inquiry.provenance.assessed" {
			priorEvaluations = observation.ProvenanceAssessments
		}
		break
	}
	if !observationFound {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: evaluation references unknown observation")
	}
	candidate := ActiveInquiryEvaluation{
		ID: evaluationID, AssessorID: assessorID, Value: value,
		Rationale: rationale, EvidenceCIDs: evidence,
	}
	for _, prior := range priorEvaluations {
		if prior.ID != evaluationID {
			continue
		}
		priorEventID := prior.EventID
		prior.EventID, prior.EventCID = "", ""
		equal, compareErr := sameJSON(prior, candidate)
		if compareErr != nil {
			return ActiveInquiryEvent{}, compareErr
		}
		if !equal {
			return ActiveInquiryEvent{}, fmt.Errorf("arkea: evaluation identity reused with different content")
		}
		for _, event := range events {
			if event.EventID == priorEventID {
				return event, nil
			}
		}
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: committed evaluation event is missing from validated history")
	}
	if version != expectedVersion {
		return ActiveInquiryEvent{}, per.ErrStaleVersion
	}
	if len(priorEvaluations) >= maxEvaluationsPerObservation {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: inquiry evaluation capacity reached")
	}
	return m.append(ctx, manifest, events, version, ActiveInquiryEvent{
		Kind: kind, OccurredAt: now, QuestionID: questionID, ObservationID: observationID,
		EvaluationID: evaluationID, AssessorID: assessorID, EvaluationValue: value,
		Rationale: rationale, EvidenceCIDs: evidence,
	})
}

// cloneActiveInquiryPerspectiveEvaluations prevents callers from mutating persisted projections.
func cloneActiveInquiryPerspectiveEvaluations(values []ActiveInquiryPerspectiveEvaluation) []ActiveInquiryPerspectiveEvaluation {
	cloned := make([]ActiveInquiryPerspectiveEvaluation, len(values))
	for i, value := range values {
		cloned[i] = value
		cloned[i].EvidenceCIDs = append([]string(nil), value.EvidenceCIDs...)
	}
	return cloned
}

// AssessObservationPerspective records one immutable validation perspective.
// The three dimensions are never reduced by majority vote.
func (m *PERActiveInquiryMemory) AssessObservationPerspective(
	ctx context.Context, questionID, observationID, evaluationID, assessorID string,
	dimension InquiryValidationDimension, value per.ZyrionValue, rationale string,
	evidenceCIDs []string, expectedVersion uint64, now time.Time,
) (ActiveInquiryEvent, error) {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil ||
		questionID == "" || observationID == "" || evaluationID == "" || assessorID == "" ||
		!dimension.Valid() || !value.Valid() || strings.TrimSpace(rationale) == "" ||
		len(rationale) > maxInquiryEvaluationRationale ||
		len(evidenceCIDs) > maxInquiryEvaluationEvidence || now.IsZero() {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: invalid inquiry perspective evaluation")
	}
	for _, cid := range evidenceCIDs {
		if strings.TrimSpace(cid) == "" {
			return ActiveInquiryEvent{}, fmt.Errorf("arkea: inquiry perspective evaluation contains empty evidence reference")
		}
	}
	evidence := uniqueSorted(append([]string(nil), evidenceCIDs...))
	m.mu.Lock()
	defer m.mu.Unlock()
	manifest, events, records, version, err := m.read(ctx)
	if err != nil {
		return ActiveInquiryEvent{}, err
	}
	record, ok := records[questionID]
	if !ok || record.Status != ActiveInquiryPending {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: inquiry is absent or not open for perspective evaluation")
	}
	var prior []ActiveInquiryPerspectiveEvaluation
	found := false
	for _, observation := range record.Observations {
		if observation.ID != observationID {
			continue
		}
		found = true
		for _, evaluation := range observation.PerspectiveAssessments {
			if evaluation.Dimension == dimension {
				prior = append(prior, evaluation)
			}
			if evaluation.ID == evaluationID {
				candidate := ActiveInquiryPerspectiveEvaluation{
					ID: evaluationID, Dimension: dimension, AssessorID: assessorID,
					Value: value, Rationale: rationale, EvidenceCIDs: evidence,
				}
				priorCopy := evaluation
				priorCopy.EventID, priorCopy.EventCID = "", ""
				if evaluation.Dimension != dimension {
					return ActiveInquiryEvent{}, fmt.Errorf("arkea: perspective evaluation identity reused across dimensions")
				}
				equal, compareErr := sameJSON(priorCopy, candidate)
				if compareErr != nil {
					return ActiveInquiryEvent{}, compareErr
				}
				if !equal {
					return ActiveInquiryEvent{}, fmt.Errorf("arkea: perspective evaluation identity reused with different content")
				}
				for _, event := range events {
					if event.EventID == evaluation.EventID {
						return event, nil
					}
				}
				return ActiveInquiryEvent{}, fmt.Errorf("arkea: committed perspective evaluation event missing from history")
			}
		}
	}
	if !found {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: perspective evaluation references unknown observation")
	}
	if version != expectedVersion {
		return ActiveInquiryEvent{}, per.ErrStaleVersion
	}
	if len(prior) >= maxEvaluationsPerObservation {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: inquiry perspective evaluation capacity reached")
	}
	return m.append(ctx, manifest, events, version, ActiveInquiryEvent{
		Kind: "inquiry.observation.perspective.assessed", OccurredAt: now,
		QuestionID: questionID, ObservationID: observationID, EvaluationID: evaluationID,
		EvaluationDimension: dimension, AssessorID: assessorID, EvaluationValue: value,
		Rationale: rationale, EvidenceCIDs: evidence,
	})
}

// ActiveInquiryPerspectiveSynthesis is a deterministic, conservative view over
// committed perspective records. It is not a new authority or a truth oracle.
type ActiveInquiryPerspectiveSynthesis struct {
	InternalValue   per.ZyrionValue                      `json:"internal_value"`
	RelationalValue per.ZyrionValue                      `json:"relational_value"`
	ExternalValue   per.ZyrionValue                      `json:"external_value"`
	UnifiedValue    per.ZyrionValue                      `json:"unified_value"`
	Complete        bool                                 `json:"complete"`
	Disagreement    bool                                 `json:"disagreement"`
	Missing         []InquiryValidationDimension         `json:"missing,omitempty"`
	Assessments     []ActiveInquiryPerspectiveEvaluation `json:"assessments"`
}

func synthesizePerspectiveDimension(values []ActiveInquiryPerspectiveEvaluation, dimension InquiryValidationDimension) (per.ZyrionValue, bool) {
	found := false
	value := per.ZyrionIndeterminate
	for _, evaluation := range values {
		if evaluation.Dimension != dimension {
			continue
		}
		if !found {
			value, found = evaluation.Value, true
			continue
		}
		if value != evaluation.Value {
			return per.ZyrionIndeterminate, true
		}
	}
	if !found {
		return per.ZyrionIndeterminate, false
	}
	return value, true
}

// SynthesizeActiveInquiryPerspectives requires all three dimensions to agree
// on the same definite value. Missing, Indeterminate, or conflicting
// assessments remain Indeterminate; no majority or opaque score is used.
func SynthesizeActiveInquiryPerspectives(values []ActiveInquiryPerspectiveEvaluation) ActiveInquiryPerspectiveSynthesis {
	internal, hasInternal := synthesizePerspectiveDimension(values, InquiryValidationInternal)
	relational, hasRelational := synthesizePerspectiveDimension(values, InquiryValidationRelational)
	external, hasExternal := synthesizePerspectiveDimension(values, InquiryValidationExternal)
	missing := make([]InquiryValidationDimension, 0, 3)
	if !hasInternal {
		missing = append(missing, InquiryValidationInternal)
	}
	if !hasRelational {
		missing = append(missing, InquiryValidationRelational)
	}
	if !hasExternal {
		missing = append(missing, InquiryValidationExternal)
	}
	complete := len(missing) == 0
	disagreement := complete && (internal != relational || internal != external)
	unified := per.ZyrionIndeterminate
	if complete && !disagreement && internal != per.ZyrionIndeterminate {
		unified = internal
	}
	return ActiveInquiryPerspectiveSynthesis{
		InternalValue: internal, RelationalValue: relational, ExternalValue: external,
		UnifiedValue: unified, Complete: complete, Disagreement: disagreement,
		Missing: missing, Assessments: cloneActiveInquiryPerspectiveEvaluations(values),
	}
}

// SynthesizeObservationPerspectives reads the validated durable records for one
// observation and returns their conservative three-perspective synthesis.
func (m *PERActiveInquiryMemory) SynthesizeObservationPerspectives(
	ctx context.Context, questionID, observationID string,
) (ActiveInquiryPerspectiveSynthesis, error) {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil || questionID == "" || observationID == "" {
		return ActiveInquiryPerspectiveSynthesis{}, fmt.Errorf("arkea: invalid perspective synthesis request")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, _, records, _, err := m.read(ctx)
	if err != nil {
		return ActiveInquiryPerspectiveSynthesis{}, err
	}
	record, ok := records[questionID]
	if !ok {
		return ActiveInquiryPerspectiveSynthesis{}, fmt.Errorf("arkea: inquiry not found")
	}
	for _, observation := range record.Observations {
		if observation.ID == observationID {
			return SynthesizeActiveInquiryPerspectives(observation.PerspectiveAssessments), nil
		}
	}
	return ActiveInquiryPerspectiveSynthesis{}, fmt.Errorf("arkea: observation not found")
}

func cloneActiveInquiryConsumptions(values []ActiveInquiryConsumption) []ActiveInquiryConsumption {
	cloned := make([]ActiveInquiryConsumption, len(values))
	for i, value := range values {
		cloned[i] = value
		cloned[i].AssessmentIDs = append([]string(nil), value.AssessmentIDs...)
	}
	return cloned
}

// validConsumedAssessmentSet requires the semantic assessment and all three
// validation perspectives to be explicitly named. Provenance evaluations may
// also be included, but remain a separate evidence dimension.
func validConsumedAssessmentSet(observation *ActiveInquiryObservation, ids []string) bool {
	if observation == nil || len(ids) == 0 || len(ids) > maxInquiryEvaluationEvidence {
		return false
	}
	wanted := uniqueSorted(append([]string(nil), ids...))
	if len(wanted) != len(ids) {
		return false
	}
	known := make(map[string]struct{})
	selectedDimensions := make(map[InquiryValidationDimension]bool)
	hasSelectedSemantic := false
	for _, evaluation := range observation.Assessments {
		known[evaluation.ID] = struct{}{}
	}
	for _, evaluation := range observation.ProvenanceAssessments {
		known[evaluation.ID] = struct{}{}
	}
	for _, evaluation := range observation.PerspectiveAssessments {
		known[evaluation.ID] = struct{}{}
	}
	for _, id := range wanted {
		if _, ok := known[id]; !ok {
			return false
		}
		for _, evaluation := range observation.Assessments {
			if evaluation.ID == id {
				hasSelectedSemantic = true
			}
		}
		for _, evaluation := range observation.PerspectiveAssessments {
			if evaluation.ID == id {
				selectedDimensions[evaluation.Dimension] = true
			}
		}
	}
	return hasSelectedSemantic &&
		selectedDimensions[InquiryValidationInternal] &&
		selectedDimensions[InquiryValidationRelational] &&
		selectedDimensions[InquiryValidationExternal]
}

func findCommittedReassessment(events []IntellectualRevision, eventID string) (IntellectualRevision, bool) {
	for _, event := range events {
		if event.EventID == eventID && event.Kind == "hypothesis.revised" && event.Reassessment != nil {
			return event, true
		}
	}
	return IntellectualRevision{}, false
}

func reassessmentContainsFact(revision IntellectualRevision, fact ReasoningFact) (bool, error) {
	if revision.Reassessment == nil {
		return false, nil
	}
	for _, observation := range revision.Reassessment.Observations {
		equal, err := sameJSON(observation, fact)
		if err != nil {
			return false, err
		}
		if equal {
			return true, nil
		}
	}
	return false, nil
}

// ConsumeObservation records that a specific committed reassessment used this
// observation and the named semantic/three-perspective evaluations. The
// intellectual revision must already exist in PER; this operation cannot
// create or alter that revision.
func (m *PERActiveInquiryMemory) ConsumeObservation(
	ctx context.Context, intellectualMemory *PERIntellectualMemory,
	questionID, observationID, reassessmentEventID string, assessmentIDs []string,
	expectedVersion uint64, now time.Time,
) (ActiveInquiryEvent, error) {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil ||
		intellectualMemory == nil || intellectualMemory.entity == nil ||
		questionID == "" || observationID == "" || reassessmentEventID == "" || now.IsZero() {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: invalid inquiry consumption request")
	}
	if intellectualMemory.entity.Identity().RootCID != m.entity.Identity().RootCID {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: inquiry and intellectual memory have different owners")
	}
	ids := uniqueSorted(append([]string(nil), assessmentIDs...))
	if len(ids) != len(assessmentIDs) || len(ids) == 0 {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: consumption requires unique assessment IDs")
	}
	intellectualEvents, err := intellectualMemory.Events(ctx)
	if err != nil {
		return ActiveInquiryEvent{}, err
	}
	revision, ok := findCommittedReassessment(intellectualEvents, reassessmentEventID)
	if !ok || revision.RootCID != m.entity.Identity().RootCID {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: referenced committed reassessment does not exist for this owner")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	manifest, events, records, version, err := m.read(ctx)
	if err != nil {
		return ActiveInquiryEvent{}, err
	}
	record, ok := records[questionID]
	if !ok || record.Status != ActiveInquiryPending {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: inquiry is absent or not open for consumption")
	}
	var observation *ActiveInquiryObservation
	for index := range record.Observations {
		if record.Observations[index].ID == observationID {
			observation = &record.Observations[index]
			break
		}
	}
	if observation == nil {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: observation to consume does not exist")
	}
	if !validConsumedAssessmentSet(observation, ids) {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: consumption requires a semantic assessment and all three perspective assessments")
	}
	contains, err := reassessmentContainsFact(revision, observation.Fact)
	if err != nil {
		return ActiveInquiryEvent{}, err
	}
	if !contains {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: committed reassessment does not contain the exact observation fact")
	}
	for _, prior := range observation.Consumptions {
		if prior.ReassessmentEventID != reassessmentEventID {
			continue
		}
		if prior.ReassessmentEventCID != revision.EventCID || prior.HypothesisID != revision.HypothesisID ||
			prior.HypothesisRevision != revision.Revision || !sameStringSlices(prior.AssessmentIDs, ids) {
			return ActiveInquiryEvent{}, fmt.Errorf("arkea: observation consumption identity conflicts with prior content")
		}
		for _, event := range events {
			if event.EventID == prior.EventID {
				return event, nil
			}
		}
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: committed consumption event is missing from validated history")
	}
	if version != expectedVersion {
		return ActiveInquiryEvent{}, per.ErrStaleVersion
	}
	return m.append(ctx, manifest, events, version, ActiveInquiryEvent{
		Kind: "inquiry.observation.consumed", OccurredAt: now.UTC(),
		QuestionID: questionID, ObservationID: observationID,
		ReassessmentEventID: revision.EventID, ReassessmentEventCID: revision.EventCID,
		HypothesisID: revision.HypothesisID, HypothesisRevision: revision.Revision,
		AssessmentIDs: ids,
	})
}

func sameStringSlices(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

// VerifyConsumptionLinks cross-checks every inquiry consumption against the
// authoritative intellectual revision stream after recovery.
func (m *PERActiveInquiryMemory) VerifyConsumptionLinks(
	ctx context.Context, intellectualMemory *PERIntellectualMemory,
) error {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil ||
		intellectualMemory == nil || intellectualMemory.entity == nil ||
		intellectualMemory.entity.Identity().RootCID != m.entity.Identity().RootCID {
		return fmt.Errorf("arkea: invalid inquiry consumption verification context")
	}
	inquiryEvents, err := m.Events(ctx)
	if err != nil {
		return err
	}
	intellectualEvents, err := intellectualMemory.Events(ctx)
	if err != nil {
		return err
	}
	records, err := m.Records(ctx)
	if err != nil {
		return err
	}
	observations := make(map[string]ReasoningFact)
	for _, record := range records {
		for _, observation := range record.Observations {
			observations[record.Question.ID+"\x00"+observation.ID] = observation.Fact
		}
	}
	for _, event := range inquiryEvents {
		if event.Kind != "inquiry.observation.consumed" {
			continue
		}
		revision, ok := findCommittedReassessment(intellectualEvents, event.ReassessmentEventID)
		if !ok || revision.EventCID != event.ReassessmentEventCID ||
			revision.HypothesisID != event.HypothesisID || revision.Revision != event.HypothesisRevision {
			return fmt.Errorf("arkea: inquiry consumption references a missing or mismatched intellectual revision")
		}
		fact, ok := observations[event.QuestionID+"\x00"+event.ObservationID]
		if !ok {
			return fmt.Errorf("arkea: consumed observation is missing")
		}
		contains, err := reassessmentContainsFact(revision, fact)
		if err != nil {
			return err
		}
		if !contains {
			return fmt.Errorf("arkea: consumed observation is not present in its referenced reassessment")
		}
	}
	return nil
}

// DispositionInquiry explicitly closes, cancels, or expires an open inquiry.
// Receiving or consuming observations never dispositions an inquiry implicitly.
func (m *PERActiveInquiryMemory) DispositionInquiry(
	ctx context.Context,
	questionID string,
	disposition ActiveInquiryStatus,
	reason string,
	expectedVersion uint64,
	now time.Time,
) (ActiveInquiryEvent, error) {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil ||
		strings.TrimSpace(questionID) == "" || !disposition.IsDisposition() ||
		reason == "" || reason != strings.TrimSpace(reason) ||
		len(reason) > maxInquiryDispositionReason || now.IsZero() {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: invalid inquiry disposition request")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	manifest, events, records, version, err := m.read(ctx)
	if err != nil {
		return ActiveInquiryEvent{}, err
	}
	record, exists := records[questionID]
	if !exists {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: inquiry not found")
	}
	if record.Status == disposition && record.DispositionEventID != "" {
		if record.DispositionReason != reason {
			return ActiveInquiryEvent{}, fmt.Errorf("arkea: inquiry disposition identity reused with different reason")
		}
		for _, event := range events {
			if event.EventID == record.DispositionEventID {
				return event, nil
			}
		}
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: committed inquiry disposition event is missing from history")
	}
	if record.Status != ActiveInquiryPending {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: inquiry is already dispositioned or follows a legacy answered lifecycle")
	}
	if version != expectedVersion {
		return ActiveInquiryEvent{}, per.ErrStaleVersion
	}
	return m.append(ctx, manifest, events, version, ActiveInquiryEvent{
		Kind: "inquiry.dispositioned", OccurredAt: now.UTC(),
		QuestionID: questionID, DispositionStatus: disposition, DispositionReason: reason,
	})
}
