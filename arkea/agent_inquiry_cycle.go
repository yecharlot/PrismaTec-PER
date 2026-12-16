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

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

type AgentInquiryCycleStatus string

const (
	AgentInquiryNoActiveGoals        AgentInquiryCycleStatus = "no-active-goals"
	AgentInquiryNoBoundHypotheses    AgentInquiryCycleStatus = "no-bound-hypotheses"
	AgentInquiryAwaitingEvidence     AgentInquiryCycleStatus = "awaiting-evidence"
	AgentInquiryNoQuestions          AgentInquiryCycleStatus = "no-questions"
	AgentInquiryCommitted            AgentInquiryCycleStatus = "inquiry-committed"
	AgentInquiryAwaitingObservations AgentInquiryCycleStatus = "awaiting-observations"
	AgentInquiryAlreadyDisposed      AgentInquiryCycleStatus = "inquiry-already-disposed"
)

// AgentInquiryCycleResult reports the durable result of one bounded inquiry
// planning pass. Subgoals are persisted before inquiry events, so a retry after
// interruption can finish opening the inquiry without duplicating the goal.
type AgentInquiryCycleResult struct {
	RootCID         per.RootCID             `json:"root_cid"`
	InitialVersion  uint64                  `json:"initial_version"`
	FinalVersion    uint64                  `json:"final_version"`
	Status          AgentInquiryCycleStatus `json:"status"`
	Subgoals        []AgentGoal             `json:"subgoals,omitempty"`
	Plan            *GraphActiveInquiryPlan `json:"plan,omitempty"`
	Event           *ActiveInquiryEvent     `json:"event,omitempty"`
	ExistingRecords []ActiveInquiryRecord   `json:"existing_records,omitempty"`
}

// RunPersistentAgentInquiryCycle derives inquiries only from hypotheses
// explicitly referenced by active root goals and already committed in the
// agent's intellectual graph. It verifies observation content by CID, persists
// justified subgoals through PER, then commits the inquiry plan through the
// same PER entity. It does not invent hypotheses, rules, evidence, or authority.
func RunPersistentAgentInquiryCycle(
	ctx context.Context,
	entity *per.Entity,
	store *per.IPFSStore,
	actorID, agentCapability, graphCapability, inquiryCapability string,
	maxQuestions int,
	now time.Time,
) (AgentInquiryCycleResult, error) {
	if ctx == nil || entity == nil || store == nil || strings.TrimSpace(actorID) == "" ||
		strings.TrimSpace(agentCapability) == "" || strings.TrimSpace(graphCapability) == "" || strings.TrimSpace(inquiryCapability) == "" || maxQuestions < 1 || maxQuestions > 256 || now.IsZero() {
		return AgentInquiryCycleResult{}, fmt.Errorf("arkea: invalid persistent agent inquiry-cycle request")
	}
	state, err := LoadPersistentAgentState(entity)
	if err != nil {
		return AgentInquiryCycleResult{}, err
	}
	result := AgentInquiryCycleResult{
		RootCID: entity.Identity().RootCID, InitialVersion: entity.Snapshot().Version,
		FinalVersion: entity.Snapshot().Version,
	}
	activeRoots := make([]AgentGoal, 0)
	for _, goal := range state.Goals {
		if goal.ParentID == "" && goal.Status == AgentGoalActive && len(goal.HypothesisIDs) > 0 {
			activeRoots = append(activeRoots, goal)
		}
	}
	if len(activeRoots) == 0 {
		result.Status = AgentInquiryNoActiveGoals
		return result, nil
	}
	sort.Slice(activeRoots, func(i, j int) bool { return activeRoots[i].ID < activeRoots[j].ID })

	graphStore, err := NewPERIntellectualGraph(entity, store, actorID, graphCapability)
	if err != nil {
		return AgentInquiryCycleResult{}, err
	}
	memory, err := NewPERActiveInquiryMemory(entity, store, actorID, inquiryCapability)
	if err != nil {
		return AgentInquiryCycleResult{}, err
	}
	graph, err := graphStore.Load(ctx)
	if err != nil {
		return AgentInquiryCycleResult{}, err
	}
	facts, err := ReasoningFactsFromGraphWithEvidence(ctx, graph, store)
	if err != nil {
		return AgentInquiryCycleResult{}, fmt.Errorf("arkea: verify graph observations for agent inquiry: %w", err)
	}
	if len(facts) == 0 {
		result.Status = AgentInquiryAwaitingEvidence
		return result, nil
	}

	hypothesesByID := make(map[string]CompositionHypothesis)
	latest := make(map[string]GraphObject)
	for _, object := range graph.Objects {
		if object.Kind != GraphObjectHypothesis || !strings.HasPrefix(object.ID, "memory-hypothesis:") {
			continue
		}
		prior, ok := latest[object.ID]
		if !ok || object.Version > prior.Version {
			latest[object.ID] = object
		}
	}
	for objectID, object := range latest {
		var envelope struct {
			Hypothesis *CompositionHypothesis `json:"hypothesis"`
		}
		if err := json.Unmarshal(object.Payload, &envelope); err != nil || envelope.Hypothesis == nil {
			return AgentInquiryCycleResult{}, fmt.Errorf("arkea: committed hypothesis object %q has invalid payload", objectID)
		}
		id := strings.TrimPrefix(objectID, "memory-hypothesis:")
		if id == "" || envelope.Hypothesis.Candidate.ID != id {
			return AgentInquiryCycleResult{}, fmt.Errorf("arkea: committed hypothesis object %q has mismatched identity", objectID)
		}
		hypothesesByID[id] = *envelope.Hypothesis
	}
	parentByHypothesis := make(map[string]AgentGoal)
	selected := make([]CompositionHypothesis, 0)
	for _, goal := range activeRoots {
		seen := make(map[string]struct{})
		for _, rawID := range goal.HypothesisIDs {
			id := strings.TrimSpace(rawID)
			if id == "" {
				return AgentInquiryCycleResult{}, fmt.Errorf("arkea: goal %q contains an empty hypothesis reference", goal.ID)
			}
			if _, duplicate := seen[id]; duplicate {
				return AgentInquiryCycleResult{}, fmt.Errorf("arkea: goal %q repeats hypothesis %q", goal.ID, id)
			}
			seen[id] = struct{}{}
			hypothesis, ok := hypothesesByID[id]
			if !ok {
				return AgentInquiryCycleResult{}, fmt.Errorf("arkea: goal %q references hypothesis %q absent from the committed graph", goal.ID, id)
			}
			if prior, exists := parentByHypothesis[id]; exists && prior.ID != goal.ID {
				return AgentInquiryCycleResult{}, fmt.Errorf("arkea: hypothesis %q is ambiguously assigned to multiple active goals", id)
			}
			parentByHypothesis[id] = goal
			selected = append(selected, hypothesis)
		}
	}
	if len(selected) == 0 {
		result.Status = AgentInquiryNoBoundHypotheses
		return result, nil
	}
	sort.Slice(selected, func(i, j int) bool { return selected[i].Candidate.ID < selected[j].Candidate.ID })

	plan, err := graphStore.PlanGraphActiveInquiries(ctx, selected, facts, maxQuestions)
	if err != nil {
		return AgentInquiryCycleResult{}, err
	}
	if len(plan.Plan.Questions) == 0 {
		result.Status = AgentInquiryNoQuestions
		return result, nil
	}

	records, err := memory.Records(ctx)
	if err != nil {
		return AgentInquiryCycleResult{}, err
	}
	recordByQuestion := make(map[string]ActiveInquiryRecord, len(records))
	for _, record := range records {
		recordByQuestion[record.Question.ID] = record
	}
	newQuestions := make([]InquiryQuestion, 0, len(plan.Plan.Questions))
	neededHypotheses := make(map[string]struct{})
	for _, question := range plan.Plan.Questions {
		if existing, ok := recordByQuestion[question.ID]; ok {
			result.ExistingRecords = append(result.ExistingRecords, existing)
			continue
		}
		newQuestions = append(newQuestions, question)
		for _, path := range question.Paths {
			neededHypotheses[path.HypothesisID] = struct{}{}
		}
	}
	if len(newQuestions) == 0 {
		result.Status = AgentInquiryAwaitingObservations
		for _, record := range result.ExistingRecords {
			if record.Status.IsDisposition() {
				result.Status = AgentInquiryAlreadyDisposed
				break
			}
		}
		return result, nil
	}

	existingSubgoals := make(map[string]struct{})
	for _, goal := range state.Goals {
		if goal.HypothesisID != "" {
			existingSubgoals[goal.ParentID+"\x00"+goal.HypothesisID] = struct{}{}
		}
	}
	for hypothesisID := range neededHypotheses {
		parent := parentByHypothesis[hypothesisID]
		key := parent.ID + "\x00" + hypothesisID
		if _, exists := existingSubgoals[key]; exists {
			continue
		}
		sum := sha256.Sum256([]byte(string(result.RootCID) + "\x00" + parent.ID + "\x00" + hypothesisID))
		subgoal := AgentGoal{
			ID: "inquiry:" + hex.EncodeToString(sum[:12]), ParentID: parent.ID,
			Description: "Gather evidence to assess hypothesis " + hypothesisID,
			Priority:    parent.Priority, Status: AgentGoalActive, HypothesisID: hypothesisID,
			Rationale: "Derived from an active parent goal and a hypothesis already committed in the intellectual graph; no truth value is assumed.",
		}
		state.Goals = append(state.Goals, subgoal)
		result.Subgoals = append(result.Subgoals, subgoal)
	}
	if len(result.Subgoals) > 0 {
		// A prior decision belongs to its earlier snapshot. The PER history keeps
		// that decision; the current descriptor must not relabel it as current.
		state.LastDecision = nil
		expected := entity.Snapshot().Version
		if err := CommitPersistentAgentState(ctx, entity, actorID, agentCapability, expected, state); err != nil {
			return AgentInquiryCycleResult{}, fmt.Errorf("arkea: persist derived inquiry subgoals: %w", err)
		}
	}

	// Re-plan after the goal transition so the inquiry is fenced to the exact
	// current PER version rather than the version observed before subgoal commit.
	plan, err = graphStore.PlanGraphActiveInquiries(ctx, selected, facts, maxQuestions)
	if err != nil {
		return AgentInquiryCycleResult{}, err
	}
	plan.Plan.Questions = newQuestions
	usedHypotheses := make(map[string]struct{})
	for _, question := range newQuestions {
		for _, path := range question.Paths {
			usedHypotheses[path.HypothesisID] = struct{}{}
		}
	}
	refs := make([]GraphObjectRef, 0, len(usedHypotheses))
	for _, ref := range plan.HypothesisRefs {
		id := strings.TrimPrefix(ref.ObjectID, "memory-hypothesis:")
		if _, ok := usedHypotheses[id]; ok {
			refs = append(refs, ref)
		}
	}
	plan.HypothesisRefs = refs
	plan.Plan.ID = activeInquiryPlanDigest(plan.Plan)
	plan.BindingDigest = graphActiveInquiryBindingDigest(plan)
	event, err := CommitGraphActiveInquiryPlan(ctx, graphStore, memory, plan, now)
	if err != nil {
		return AgentInquiryCycleResult{}, fmt.Errorf("arkea: commit graph-derived inquiry plan: %w", err)
	}
	result.Status = AgentInquiryCommitted
	result.FinalVersion = entity.Snapshot().Version
	result.Plan = &plan
	result.Event = &event
	return result, nil
}
