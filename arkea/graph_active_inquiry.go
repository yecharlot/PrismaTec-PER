package arkea

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// GraphActiveInquiryPlan binds a proposed inquiry agenda to one exact,
// validated intellectual-graph snapshot. It is a proposal until committed
// through PERActiveInquiryMemory.
type GraphActiveInquiryPlan struct {
	Plan           ActiveInquiryPlan `json:"plan"`
	RootCID        string            `json:"root_cid"`
	EntityVersion  uint64            `json:"entity_version"`
	GraphDigest    string            `json:"graph_digest"`
	HypothesisRefs []GraphObjectRef  `json:"hypothesis_refs"`
	BindingDigest  string            `json:"binding_digest"`
}

// PlanGraphActiveInquiries derives active inquiries only from composition
// hypotheses represented by the latest committed graph object versions.
// Facts must carry evidence references already represented in that graph.
// It never writes to PER.
func (m *PERIntellectualGraph) PlanGraphActiveInquiries(
	ctx context.Context,
	hypotheses []CompositionHypothesis,
	facts []ReasoningFact,
	maxQuestions int,
) (GraphActiveInquiryPlan, error) {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil {
		return GraphActiveInquiryPlan{}, fmt.Errorf("arkea: graph-backed inquiry requires a live PER graph and context")
	}
	if len(hypotheses) == 0 || len(hypotheses) > 128 || len(facts) == 0 || len(facts) > 2048 {
		return GraphActiveInquiryPlan{}, fmt.Errorf("arkea: graph-backed inquiry requires 1..128 hypotheses and 1..2048 facts")
	}
	observedVersion := m.CurrentVersion()
	graph, err := m.Load(ctx)
	if err != nil {
		return GraphActiveInquiryPlan{}, fmt.Errorf("arkea: load graph for inquiry planning: %w", err)
	}
	if m.CurrentVersion() != observedVersion {
		return GraphActiveInquiryPlan{}, fmt.Errorf("arkea: PER entity changed while loading graph snapshot")
	}
	if err := graph.Validate(); err != nil {
		return GraphActiveInquiryPlan{}, fmt.Errorf("arkea: invalid source graph: %w", err)
	}
	graphJSON, err := graph.CanonicalJSON()
	if err != nil {
		return GraphActiveInquiryPlan{}, err
	}
	digest := sha256.Sum256(graphJSON)
	graphDigest := hex.EncodeToString(digest[:])

	latest := make(map[string]GraphObject)
	for _, object := range graph.Objects {
		if object.Kind != GraphObjectHypothesis {
			continue
		}
		prior, ok := latest[object.ID]
		if !ok || object.Version > prior.Version {
			latest[object.ID] = object
		}
	}
	graphEvidence := make(map[string]struct{})
	for _, object := range graph.Objects {
		for _, cid := range object.EvidenceCIDs {
			graphEvidence[cid] = struct{}{}
		}
	}
	for i, fact := range facts {
		if err := validateFact(fact); err != nil {
			return GraphActiveInquiryPlan{}, fmt.Errorf("arkea: graph inquiry fact %d: %w", i, err)
		}
		if len(fact.EvidenceCIDs) == 0 {
			return GraphActiveInquiryPlan{}, fmt.Errorf("arkea: graph inquiry fact %d has no evidence reference", i)
		}
		for _, cid := range fact.EvidenceCIDs {
			if _, ok := graphEvidence[cid]; !ok {
				return GraphActiveInquiryPlan{}, fmt.Errorf("arkea: fact evidence %q is not represented in the committed graph", cid)
			}
		}
	}

	ordered := append([]CompositionHypothesis(nil), hypotheses...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Candidate.ID < ordered[j].Candidate.ID })
	refsByHypothesis := make(map[string]GraphObjectRef, len(ordered))
	evidenceByHypothesis := make(map[string][]string, len(ordered))
	refs := make([]GraphObjectRef, 0, len(ordered))
	seen := make(map[string]struct{}, len(ordered))
	for _, hypothesis := range ordered {
		id := strings.TrimSpace(hypothesis.Candidate.ID)
		if id == "" {
			return GraphActiveInquiryPlan{}, fmt.Errorf("arkea: graph inquiry hypothesis has no candidate ID")
		}
		if _, ok := seen[id]; ok {
			return GraphActiveInquiryPlan{}, fmt.Errorf("arkea: duplicate graph inquiry hypothesis %q", id)
		}
		seen[id] = struct{}{}
		objectID := "memory-hypothesis:" + id
		object, ok := latest[objectID]
		if !ok {
			return GraphActiveInquiryPlan{}, fmt.Errorf("arkea: hypothesis %q has no committed graph object", id)
		}
		var envelope struct {
			Hypothesis *CompositionHypothesis `json:"hypothesis"`
		}
		if err := json.Unmarshal(object.Payload, &envelope); err != nil || envelope.Hypothesis == nil {
			return GraphActiveInquiryPlan{}, fmt.Errorf("arkea: graph hypothesis %q has an unsupported payload", id)
		}
		stored, err := json.Marshal(envelope.Hypothesis)
		if err != nil {
			return GraphActiveInquiryPlan{}, err
		}
		provided, err := json.Marshal(hypothesis)
		if err != nil {
			return GraphActiveInquiryPlan{}, err
		}
		if string(stored) != string(provided) {
			return GraphActiveInquiryPlan{}, fmt.Errorf("arkea: supplied hypothesis %q differs from its committed graph version", id)
		}
		if len(object.EvidenceCIDs) == 0 {
			return GraphActiveInquiryPlan{}, fmt.Errorf("arkea: graph hypothesis %q has no source-event evidence", id)
		}
		ref := GraphObjectRef{RootCID: object.RootCID, ObjectID: object.ID, Version: object.Version}
		refsByHypothesis[id] = ref
		evidenceByHypothesis[id] = append([]string(nil), object.EvidenceCIDs...)
		refs = append(refs, ref)
	}

	plan, err := PlanActiveInquiries(ordered, facts, maxQuestions)
	if err != nil {
		return GraphActiveInquiryPlan{}, err
	}
	for i := range plan.Questions {
		question := &plan.Questions[i]
		var rationaleRefs []string
		for _, path := range question.Paths {
			ref, ok := refsByHypothesis[path.HypothesisID]
			if !ok {
				return GraphActiveInquiryPlan{}, fmt.Errorf("arkea: inquiry path refers to an unbound hypothesis %q", path.HypothesisID)
			}
			rationaleRefs = append(rationaleRefs, fmt.Sprintf("%s@%d", ref.ObjectID, ref.Version))
			question.EvidenceCIDs = append(question.EvidenceCIDs, evidenceByHypothesis[path.HypothesisID]...)
		}
		question.EvidenceCIDs = uniqueSorted(question.EvidenceCIDs)
		rationaleRefs = uniqueSorted(rationaleRefs)
		question.Rationale += fmt.Sprintf(" Source graph snapshot sha256:%s; hypothesis versions: %s.", graphDigest, strings.Join(rationaleRefs, ", "))
	}
	plan.ID = activeInquiryPlanDigest(plan)
	result := GraphActiveInquiryPlan{
		Plan: plan, RootCID: string(graph.RootCID), EntityVersion: observedVersion,
		GraphDigest: graphDigest, HypothesisRefs: refs,
	}
	result.BindingDigest = graphActiveInquiryBindingDigest(result)
	return result, nil
}

// CommitGraphActiveInquiryPlan persists a graph-derived agenda through the
// existing PER inquiry event stream. Graph and inquiry memory must share the
// same Entity instance so the expected-version check fences intervening writes.
func CommitGraphActiveInquiryPlan(
	ctx context.Context,
	graphStore *PERIntellectualGraph,
	memory *PERActiveInquiryMemory,
	plan GraphActiveInquiryPlan,
	now time.Time,
) (ActiveInquiryEvent, error) {
	if ctx == nil || graphStore == nil || graphStore.entity == nil || memory == nil ||
		memory.entity == nil || graphStore.entity != memory.entity || graphStore.store != memory.store || now.IsZero() {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: graph inquiry commit requires the same PER entity and IPFS store")
	}
	if plan.RootCID != string(graphStore.entity.Identity().RootCID) ||
		plan.EntityVersion != graphStore.CurrentVersion() ||
		plan.GraphDigest == "" || plan.Plan.ID != activeInquiryPlanDigest(plan.Plan) ||
		plan.BindingDigest == "" || plan.BindingDigest != graphActiveInquiryBindingDigest(plan) ||
		len(plan.HypothesisRefs) == 0 || len(plan.Plan.Questions) == 0 || plan.Plan.Truncated {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: graph inquiry plan is stale, incomplete, or altered")
	}
	graph, err := graphStore.Load(ctx)
	if err != nil {
		return ActiveInquiryEvent{}, err
	}
	graphJSON, err := graph.CanonicalJSON()
	if err != nil {
		return ActiveInquiryEvent{}, err
	}
	digest := sha256.Sum256(graphJSON)
	if hex.EncodeToString(digest[:]) != plan.GraphDigest {
		return ActiveInquiryEvent{}, fmt.Errorf("arkea: graph changed after inquiry planning")
	}
	refsByHypothesis := make(map[string]GraphObjectRef, len(plan.HypothesisRefs))
	for _, ref := range plan.HypothesisRefs {
		if ref.RootCID != graph.RootCID || ref.External || !strings.HasPrefix(ref.ObjectID, "memory-hypothesis:") {
			return ActiveInquiryEvent{}, fmt.Errorf("arkea: inquiry plan contains an invalid graph hypothesis reference")
		}
		id := strings.TrimPrefix(ref.ObjectID, "memory-hypothesis:")
		if id == "" {
			return ActiveInquiryEvent{}, fmt.Errorf("arkea: inquiry plan contains an empty graph hypothesis identity")
		}
		if _, exists := refsByHypothesis[id]; exists {
			return ActiveInquiryEvent{}, fmt.Errorf("arkea: inquiry plan repeats a graph hypothesis reference")
		}
		latestVersion := uint64(0)
		for _, object := range graph.Objects {
			if object.RootCID == ref.RootCID && object.ID == ref.ObjectID && object.Kind == GraphObjectHypothesis && object.Version > latestVersion {
				latestVersion = object.Version
			}
		}
		if latestVersion == 0 || latestVersion != ref.Version {
			return ActiveInquiryEvent{}, fmt.Errorf("arkea: inquiry plan does not reference the latest graph hypothesis version")
		}
		refsByHypothesis[id] = ref
	}
	for _, question := range plan.Plan.Questions {
		for _, path := range question.Paths {
			if _, ok := refsByHypothesis[path.HypothesisID]; !ok {
				return ActiveInquiryEvent{}, fmt.Errorf("arkea: inquiry path is not bound to a committed graph hypothesis")
			}
		}
	}
	return memory.CommitPlan(ctx, plan.Plan, plan.EntityVersion, now)
}

func activeInquiryPlanDigest(plan ActiveInquiryPlan) string {
	return activeInquiryDigest(struct {
		Hypotheses  []string          `json:"hypotheses"`
		Unresolved  []string          `json:"unresolved"`
		Questions   []InquiryQuestion `json:"questions"`
		Evaluations int               `json:"evaluations"`
		Truncated   bool              `json:"truncated"`
	}{plan.HypothesesConsidered, plan.UnresolvedHypotheses, plan.Questions, plan.Evaluations, plan.Truncated})
}

func graphActiveInquiryBindingDigest(plan GraphActiveInquiryPlan) string {
	payload, err := json.Marshal(struct {
		RootCID        string           `json:"root_cid"`
		EntityVersion  uint64           `json:"entity_version"`
		GraphDigest    string           `json:"graph_digest"`
		PlanID         string           `json:"plan_id"`
		HypothesisRefs []GraphObjectRef `json:"hypothesis_refs"`
	}{plan.RootCID, plan.EntityVersion, plan.GraphDigest, plan.Plan.ID, plan.HypothesisRefs})
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:])
}
