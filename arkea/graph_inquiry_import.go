package arkea

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

type inquiryGraphPayload struct {
	Question          InquiryQuestion     `json:"question"`
	PlanID            string              `json:"plan_id"`
	SourceEventID     string              `json:"source_event_id"`
	SourceEventCID    string              `json:"source_event_cid"`
	Status            ActiveInquiryStatus `json:"status"`
	DispositionReason string              `json:"disposition_reason,omitempty"`
}

type inquiryObservationGraphPayload struct {
	QuestionID     string        `json:"question_id"`
	ObservationID  string        `json:"observation_id"`
	SourceID       string        `json:"source_id"`
	Fact           ReasoningFact `json:"fact"`
	SourceEventID  string        `json:"source_event_id"`
	SourceEventCID string        `json:"source_event_cid"`
}

type inquiryAssessmentGraphPayload struct {
	QuestionID     string                     `json:"question_id"`
	ObservationID  string                     `json:"observation_id"`
	EvaluationID   string                     `json:"evaluation_id"`
	AssessmentKind string                     `json:"assessment_kind"`
	Dimension      InquiryValidationDimension `json:"dimension,omitempty"`
	AssessorID     string                     `json:"assessor_id"`
	Value          per.ZyrionValue            `json:"value"`
	Rationale      string                     `json:"rationale"`
	EvidenceCIDs   []string                   `json:"evidence_cids,omitempty"`
	SourceEventID  string                     `json:"source_event_id"`
	SourceEventCID string                     `json:"source_event_cid"`
}

type inquiryConsumptionGraphPayload struct {
	QuestionID           string   `json:"question_id"`
	ObservationID        string   `json:"observation_id"`
	ReassessmentEventID  string   `json:"reassessment_event_id"`
	ReassessmentEventCID string   `json:"reassessment_event_cid"`
	HypothesisID         string   `json:"hypothesis_id"`
	HypothesisRevision   uint64   `json:"hypothesis_revision"`
	AssessmentIDs        []string `json:"assessment_ids"`
	SourceEventID        string   `json:"source_event_id"`
	SourceEventCID       string   `json:"source_event_cid"`
}

// ImportActiveInquiry projects the validated PER inquiry event stream into the
// intellectual graph. The inquiry stream remains authoritative for its events;
// the graph stores immutable projections and references only. Consumption links
// are checked against the committed intellectual-memory revision stream first.
func (m *PERIntellectualGraph) ImportActiveInquiry(
	ctx context.Context,
	inquiries *PERActiveInquiryMemory,
	intellectualMemory *PERIntellectualMemory,
	expectedVersion uint64,
	now time.Time,
) (GraphImportResult, error) {
	if m == nil || m.entity == nil || m.store == nil || inquiries == nil ||
		intellectualMemory == nil || ctx == nil || now.IsZero() ||
		inquiries.entity == nil || intellectualMemory.entity == nil {
		return GraphImportResult{}, fmt.Errorf("arkea: invalid active-inquiry graph import")
	}
	owner := m.entity.Identity().RootCID
	if inquiries.entity.Identity().RootCID != owner || intellectualMemory.entity.Identity().RootCID != owner {
		return GraphImportResult{}, fmt.Errorf("arkea: graph, inquiry memory, and intellectual memory must share the owning RootCID")
	}
	if err := inquiries.VerifyConsumptionLinks(ctx, intellectualMemory); err != nil {
		return GraphImportResult{}, fmt.Errorf("arkea: inquiry consumption verification: %w", err)
	}
	inquiryEvents, err := inquiries.Events(ctx)
	if err != nil {
		return GraphImportResult{}, err
	}
	intellectualEvents, err := intellectualMemory.Events(ctx)
	if err != nil {
		return GraphImportResult{}, err
	}
	graph, err := m.Load(ctx)
	if err != nil {
		return GraphImportResult{}, err
	}

	objectsByID := make(map[string]GraphObjectRef, len(graph.Objects))
	graphObjectsByKey := make(map[string]GraphObject, len(graph.Objects))
	versions := make(map[string]uint64, len(graph.Objects))
	for _, object := range graph.Objects {
		graphObjectsByKey[graphObjectKey(object.ID, object.Version)] = object
		if object.Version > versions[object.ID] {
			versions[object.ID] = object.Version
			objectsByID[object.ID] = GraphObjectRef{RootCID: object.RootCID, ObjectID: object.ID, Version: object.Version}
		}
	}
	delta := GraphDelta{}
	addObject := func(id string, kind GraphObjectKind, payload any, provenance []GraphObjectRef, evidence []string) (GraphObjectRef, error) {
		version := versions[id] + 1
		if version == 0 || versions[id] == ^uint64(0) {
			return GraphObjectRef{}, fmt.Errorf("arkea: graph object version exhausted for %q", id)
		}
		encoded, err := json.Marshal(payload)
		if err != nil {
			return GraphObjectRef{}, err
		}
		object, err := NewGraphObject(owner, id, kind, version, encoded, provenance, evidence)
		if err != nil {
			return GraphObjectRef{}, err
		}
		delta.Objects = append(delta.Objects, object)
		ref := GraphObjectRef{RootCID: owner, ObjectID: id, Version: version}
		versions[id] = version
		objectsByID[id] = ref
		graphObjectsByKey[graphObjectKey(id, version)] = object
		return ref, nil
	}
	addSourceEvent := func(event ActiveInquiryEvent) (GraphObjectRef, error) {
		id := "source-event:active-inquiry:" + event.EventID
		if ref, ok := objectsByID[id]; ok {
			return ref, nil
		}
		object, err := graphSourceEventObject(owner, event.RootCID, "active-inquiry", event.EventID, event.EventCID, event.Kind, event.OccurredAt)
		if err != nil {
			return GraphObjectRef{}, err
		}
		delta.Objects = append(delta.Objects, object)
		ref := GraphObjectRef{RootCID: owner, ObjectID: object.ID, Version: object.Version}
		versions[object.ID] = object.Version
		objectsByID[object.ID] = ref
		return ref, nil
	}

	revisionEvidence := make(map[string]GraphObjectRef, len(intellectualEvents))
	for _, revision := range intellectualEvents {
		if revision.RootCID != owner || revision.EventCID == "" {
			return GraphImportResult{}, fmt.Errorf("arkea: intellectual revision has mismatched owner or missing CID")
		}
		id := "source-event:intellectual-memory:" + revision.EventID
		if ref, ok := objectsByID[id]; ok {
			revisionEvidence[revision.EventID] = ref
			continue
		}
		object, err := graphSourceEventObject(owner, revision.RootCID, "intellectual-memory", revision.EventID, revision.EventCID, revision.Kind, revision.OccurredAt)
		if err != nil {
			return GraphImportResult{}, err
		}
		delta.Objects = append(delta.Objects, object)
		ref := GraphObjectRef{RootCID: owner, ObjectID: object.ID, Version: object.Version}
		versions[object.ID] = object.Version
		objectsByID[object.ID] = ref
		revisionEvidence[revision.EventID] = ref
	}

	for _, event := range inquiryEvents {
		if event.RootCID != owner || event.EventID == "" || event.EventCID == "" {
			return GraphImportResult{}, fmt.Errorf("arkea: inquiry event has mismatched owner or missing identity/CID")
		}
		eventRef, err := addSourceEvent(event)
		if err != nil {
			return GraphImportResult{}, err
		}
		switch event.Kind {
		case "inquiry.plan.committed":
			for _, question := range event.Questions {
				id := "active-inquiry:" + question.ID
				if _, exists := objectsByID[id]; exists {
					continue
				}
				if _, err := addObject(id, GraphObjectInquiry, inquiryGraphPayload{
					Question: question, PlanID: event.PlanID, SourceEventID: event.EventID,
					SourceEventCID: event.EventCID, Status: ActiveInquiryPending,
				}, []GraphObjectRef{eventRef}, []string{event.EventCID}); err != nil {
					return GraphImportResult{}, err
				}
			}
		case "inquiry.dispositioned":
			inquiryID := "active-inquiry:" + event.QuestionID
			previous, exists := objectsByID[inquiryID]
			if !exists {
				return GraphImportResult{}, fmt.Errorf("arkea: disposition event %q has no projected inquiry", event.EventID)
			}
			previousObject, found := graphObjectsByKey[graphObjectKey(previous.ObjectID, previous.Version)]
			if !found {
				return GraphImportResult{}, fmt.Errorf("arkea: disposition event %q has no prior inquiry graph version", event.EventID)
			}
			var inquiryPayload inquiryGraphPayload
			if err := json.Unmarshal(previousObject.Payload, &inquiryPayload); err != nil {
				return GraphImportResult{}, err
			}
			if inquiryPayload.SourceEventID == event.EventID {
				if inquiryPayload.Status != event.DispositionStatus || inquiryPayload.DispositionReason != event.DispositionReason {
					return GraphImportResult{}, fmt.Errorf("arkea: inquiry disposition graph identity conflicts with committed event")
				}
				continue
			}
			inquiryPayload.SourceEventID = event.EventID
			inquiryPayload.SourceEventCID = event.EventCID
			inquiryPayload.Status = event.DispositionStatus
			inquiryPayload.DispositionReason = event.DispositionReason
			if _, err := addObject(inquiryID, GraphObjectInquiry, inquiryPayload,
				[]GraphObjectRef{eventRef, previous}, []string{event.EventCID}); err != nil {
				return GraphImportResult{}, err
			}
		case "inquiry.observation.received", "inquiry.answered":
			if event.Kind == "inquiry.answered" {
				inquiryID := "active-inquiry:" + event.QuestionID
				if previous, exists := objectsByID[inquiryID]; exists {
					previousObject, found := graphObjectsByKey[graphObjectKey(previous.ObjectID, previous.Version)]
					if !found {
						return GraphImportResult{}, fmt.Errorf("arkea: legacy answered inquiry has no prior graph version")
					}
					var inquiryPayload inquiryGraphPayload
					if err := json.Unmarshal(previousObject.Payload, &inquiryPayload); err != nil {
						return GraphImportResult{}, err
					}
					if inquiryPayload.SourceEventID == event.EventID {
						continue
					}
					inquiryPayload.SourceEventID = event.EventID
					inquiryPayload.SourceEventCID = event.EventCID
					inquiryPayload.Status = ActiveInquiryAnswered
					if _, err := addObject(inquiryID, GraphObjectInquiry, inquiryPayload,
						[]GraphObjectRef{eventRef, previous}, []string{event.EventCID}); err != nil {
						return GraphImportResult{}, err
					}
				}
			}
			if event.Observation == nil {
				return GraphImportResult{}, fmt.Errorf("arkea: inquiry observation event %q has no observation payload", event.EventID)
			}
			observationID := event.ObservationID
			if observationID == "" {
				observationID = "legacy:" + event.EventID
			}
			id := "active-inquiry-observation:" + event.QuestionID + ":" + observationID
			if _, exists := objectsByID[id]; exists {
				continue
			}
			if _, err := addObject(id, GraphObjectObservation, inquiryObservationGraphPayload{
				QuestionID: event.QuestionID, ObservationID: observationID, SourceID: event.SourceID,
				Fact: *event.Observation, SourceEventID: event.EventID, SourceEventCID: event.EventCID,
			}, []GraphObjectRef{eventRef}, append([]string(nil), event.Observation.EvidenceCIDs...)); err != nil {
				return GraphImportResult{}, err
			}
		case "inquiry.observation.assessed", "inquiry.provenance.assessed", "inquiry.observation.perspective.assessed":
			if event.EvaluationID == "" || !event.EvaluationValue.Valid() {
				return GraphImportResult{}, fmt.Errorf("arkea: inquiry assessment event %q is incomplete", event.EventID)
			}
			observationRef, ok := objectsByID["active-inquiry-observation:"+event.QuestionID+":"+event.ObservationID]
			if !ok {
				return GraphImportResult{}, fmt.Errorf("arkea: assessment %q has no projected observation", event.EvaluationID)
			}
			id := "active-inquiry-assessment:" + event.QuestionID + ":" + event.ObservationID + ":" + event.EvaluationID
			if _, exists := objectsByID[id]; exists {
				continue
			}
			kind := "semantic"
			if event.Kind == "inquiry.provenance.assessed" {
				kind = "provenance"
			} else if event.Kind == "inquiry.observation.perspective.assessed" {
				kind = "perspective"
				if !event.EvaluationDimension.Valid() {
					return GraphImportResult{}, fmt.Errorf("arkea: perspective assessment %q has invalid dimension", event.EvaluationID)
				}
			}
			if _, err := addObject(id, GraphObjectValidation, inquiryAssessmentGraphPayload{
				QuestionID: event.QuestionID, ObservationID: event.ObservationID,
				EvaluationID: event.EvaluationID, AssessmentKind: kind, Dimension: event.EvaluationDimension,
				AssessorID: event.AssessorID, Value: event.EvaluationValue, Rationale: event.Rationale,
				EvidenceCIDs:  append([]string(nil), event.EvidenceCIDs...),
				SourceEventID: event.EventID, SourceEventCID: event.EventCID,
			}, []GraphObjectRef{eventRef, observationRef}, append([]string(nil), event.EvidenceCIDs...)); err != nil {
				return GraphImportResult{}, err
			}
		case "inquiry.observation.consumed":
			observationRef, ok := objectsByID["active-inquiry-observation:"+event.QuestionID+":"+event.ObservationID]
			if !ok {
				return GraphImportResult{}, fmt.Errorf("arkea: consumption event %q has no projected observation", event.EventID)
			}
			provenance := []GraphObjectRef{eventRef, observationRef}
			for _, assessmentID := range event.AssessmentIDs {
				ref, ok := objectsByID["active-inquiry-assessment:"+event.QuestionID+":"+event.ObservationID+":"+assessmentID]
				if !ok {
					return GraphImportResult{}, fmt.Errorf("arkea: consumption references unprojected assessment %q", assessmentID)
				}
				provenance = append(provenance, ref)
			}
			revisionRef, ok := revisionEvidence[event.ReassessmentEventID]
			if !ok {
				return GraphImportResult{}, fmt.Errorf("arkea: consumption references missing reassessment evidence %q", event.ReassessmentEventID)
			}
			provenance = append(provenance, revisionRef)
			id := "active-inquiry-consumption:" + event.QuestionID + ":" + event.ObservationID + ":" + event.ReassessmentEventID
			if _, exists := objectsByID[id]; exists {
				continue
			}
			if _, err := addObject(id, GraphObjectInquiryConsumption, inquiryConsumptionGraphPayload{
				QuestionID: event.QuestionID, ObservationID: event.ObservationID,
				ReassessmentEventID: event.ReassessmentEventID, ReassessmentEventCID: event.ReassessmentEventCID,
				HypothesisID: event.HypothesisID, HypothesisRevision: event.HypothesisRevision,
				AssessmentIDs: append([]string(nil), event.AssessmentIDs...),
				SourceEventID: event.EventID, SourceEventCID: event.EventCID,
			}, provenance, []string{event.EventCID, event.ReassessmentEventCID}); err != nil {
				return GraphImportResult{}, err
			}
		default:
			return GraphImportResult{}, fmt.Errorf("arkea: unsupported active-inquiry event kind %q", event.Kind)
		}
	}
	if len(delta.Objects) == 0 {
		return GraphImportResult{}, nil
	}
	committed, err := m.Commit(ctx, delta, expectedVersion, now)
	if err != nil {
		return GraphImportResult{}, err
	}
	return GraphImportResult{Event: &committed, ImportedObjects: len(delta.Objects)}, nil
}
