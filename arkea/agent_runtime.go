package arkea

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const (
	AgentStateSchemaVersion = 1
	agentStateKey           = "arkea.agent.state.v1"
	maxAgentPolicyProposals = 64
)

type AgentGoalStatus string

const (
	AgentGoalActive    AgentGoalStatus = "active"
	AgentGoalSatisfied AgentGoalStatus = "satisfied"
	AgentGoalBlocked   AgentGoalStatus = "blocked"
	AgentGoalAbandoned AgentGoalStatus = "abandoned"
)

type AgentGoal struct {
	ID          string          `json:"id"`
	ParentID    string          `json:"parent_id,omitempty"`
	Description string          `json:"description"`
	Priority       int             `json:"priority"`
	Status         AgentGoalStatus `json:"status"`
	HypothesisIDs  []string        `json:"hypothesis_ids,omitempty"`
	HypothesisID   string          `json:"hypothesis_id,omitempty"`
	Rationale      string          `json:"rationale,omitempty"`
}

type AgentCapability struct {
	ID          string `json:"id"`
	Description string `json:"description"`
}

type AgentActionProposal struct {
	ID           string `json:"id"`
	GoalID       string `json:"goal_id"`
	CapabilityID string `json:"capability_id"`
	Kind         string `json:"kind"`
	Rationale    string `json:"rationale"`
	Priority     int    `json:"priority"`
	Cost         uint32 `json:"cost"`
}

type AgentBudget struct {
	MaxProposals  int    `json:"max_proposals"`
	MaxActionCost uint32 `json:"max_action_cost"`
	MaxGoalDepth  int    `json:"max_goal_depth"`
}

type AgentContext struct {
	RootCID      per.RootCID       `json:"root_cid"`
	Version      uint64            `json:"version"`
	Goals        []AgentGoal       `json:"goals"`
	Capabilities []AgentCapability `json:"capabilities"`
	Observations []ReasoningFact   `json:"observations,omitempty"`
	Budget       AgentBudget       `json:"budget"`
}

// AgentPolicy proposes declarative actions. It cannot commit state or grant authority.
type AgentPolicy interface {
	Propose(context.Context, AgentContext) ([]AgentActionProposal, error)
}

type AgentDecision struct {
	RootCID         per.RootCID         `json:"root_cid"`
	ObservedVersion uint64              `json:"observed_version"`
	Proposal        AgentActionProposal `json:"proposal"`
	Alternatives    int                 `json:"alternatives"`
}

type PersistentAgentState struct {
	SchemaVersion uint8             `json:"schema_version"`
	RootCID       per.RootCID       `json:"root_cid"`
	Goals         []AgentGoal       `json:"goals"`
	Capabilities  []AgentCapability `json:"capabilities"`
	LastDecision  *AgentDecision    `json:"last_decision,omitempty"`
	DecisionCount uint64            `json:"decision_count"`
}

type agentStateOperation struct{ payload string }

func (o agentStateOperation) Apply(state *per.MutableState) error {
	state.Set(agentStateKey, o.payload)
	return nil
}

// PlanNextAgentAction selects one eligible proposal deterministically: priority
// descending, cost ascending, then ID. It never executes the selected proposal.
func PlanNextAgentAction(ctx context.Context, policy AgentPolicy, input AgentContext) (AgentDecision, error) {
	if ctx == nil || policy == nil || input.RootCID == "" {
		return AgentDecision{}, fmt.Errorf("arkea: policy, context and RootCID are required")
	}
	if err := validateAgentBudget(input.Budget); err != nil {
		return AgentDecision{}, err
	}
	if err := validateAgentGoals(input.Goals, input.Budget.MaxGoalDepth); err != nil {
		return AgentDecision{}, err
	}
	goalByID := make(map[string]AgentGoal, len(input.Goals))
	for _, goal := range input.Goals {
		goalByID[goal.ID] = goal
	}
	capabilities := make(map[string]struct{}, len(input.Capabilities))
	for _, capability := range input.Capabilities {
		id := strings.TrimSpace(capability.ID)
		if id == "" || strings.TrimSpace(capability.Description) == "" {
			return AgentDecision{}, fmt.Errorf("arkea: capability requires ID and description")
		}
		if _, exists := capabilities[id]; exists {
			return AgentDecision{}, fmt.Errorf("arkea: duplicate capability %q", id)
		}
		capabilities[id] = struct{}{}
	}
	input = cloneAgentContext(input)
	proposals, err := policy.Propose(ctx, input)
	if err != nil {
		return AgentDecision{}, fmt.Errorf("arkea: agent policy: %w", err)
	}
	if len(proposals) > input.Budget.MaxProposals || len(proposals) > maxAgentPolicyProposals {
		return AgentDecision{}, fmt.Errorf("arkea: policy proposal count exceeds budget")
	}
	seen := make(map[string]struct{}, len(proposals))
	eligible := make([]AgentActionProposal, 0, len(proposals))
	for _, proposal := range proposals {
		if strings.TrimSpace(proposal.ID) == "" || strings.TrimSpace(proposal.GoalID) == "" ||
			strings.TrimSpace(proposal.CapabilityID) == "" || strings.TrimSpace(proposal.Kind) == "" ||
			strings.TrimSpace(proposal.Rationale) == "" || proposal.Cost == 0 {
			return AgentDecision{}, fmt.Errorf("arkea: malformed action proposal")
		}
		if _, exists := seen[proposal.ID]; exists {
			return AgentDecision{}, fmt.Errorf("arkea: duplicate action proposal %q", proposal.ID)
		}
		seen[proposal.ID] = struct{}{}
		goal, exists := goalByID[proposal.GoalID]
		if !exists || goal.Status != AgentGoalActive {
			continue
		}
		if _, exists := capabilities[proposal.CapabilityID]; !exists {
			continue
		}
		if proposal.Cost > input.Budget.MaxActionCost {
			continue
		}
		eligible = append(eligible, proposal)
	}
	if len(eligible) == 0 {
		return AgentDecision{}, fmt.Errorf("arkea: policy produced no eligible action")
	}
	sort.Slice(eligible, func(i, j int) bool {
		if eligible[i].Priority != eligible[j].Priority {
			return eligible[i].Priority > eligible[j].Priority
		}
		if eligible[i].Cost != eligible[j].Cost {
			return eligible[i].Cost < eligible[j].Cost
		}
		return eligible[i].ID < eligible[j].ID
	})
	return AgentDecision{
		RootCID: input.RootCID, ObservedVersion: input.Version,
		Proposal: eligible[0], Alternatives: len(eligible) - 1,
	}, nil
}

func validateAgentBudget(budget AgentBudget) error {
	if budget.MaxProposals < 1 || budget.MaxProposals > maxAgentPolicyProposals ||
		budget.MaxActionCost == 0 || budget.MaxGoalDepth < 1 || budget.MaxGoalDepth > 32 {
		return fmt.Errorf("arkea: invalid agent budget (proposals 1..64, positive action cost, goal depth 1..32 required)")
	}
	return nil
}

func validateAgentGoals(goals []AgentGoal, maxDepth int) error {
	if len(goals) > 4096 {
		return fmt.Errorf("arkea: goal count exceeds limit")
	}
	byID := make(map[string]AgentGoal, len(goals))
	for _, goal := range goals {
		if strings.TrimSpace(goal.ID) == "" || strings.TrimSpace(goal.Description) == "" {
			return fmt.Errorf("arkea: goal requires ID and description")
		}
		switch goal.Status {
		case AgentGoalActive, AgentGoalSatisfied, AgentGoalBlocked, AgentGoalAbandoned:
		default:
			return fmt.Errorf("arkea: invalid status for goal %q", goal.ID)
		}
		if len(goal.HypothesisIDs) > 128 {\n\t\t\treturn fmt.Errorf("arkea: goal %q exceeds hypothesis reference limit", goal.ID)\n\t\t}\n\t\tseenHypotheses := make(map[string]struct{}, len(goal.HypothesisIDs))\n\t\tfor _, hypothesisID := range goal.HypothesisIDs {\n\t\t\thypothesisID = strings.TrimSpace(hypothesisID)\n\t\t\tif hypothesisID == "" {\n\t\t\t\treturn fmt.Errorf("arkea: goal %q has an empty hypothesis reference", goal.ID)\n\t\t\t}\n\t\t\tif _, exists := seenHypotheses[hypothesisID]; exists {\n\t\t\t\treturn fmt.Errorf("arkea: goal %q repeats hypothesis %q", goal.ID, hypothesisID)\n\t\t\t}\n\t\t\tseenHypotheses[hypothesisID] = struct{}{}\n\t\t}\n\t\tif goal.HypothesisID != "" && (strings.TrimSpace(goal.HypothesisID) != goal.HypothesisID || strings.TrimSpace(goal.Rationale) == "") {\n\t\t\treturn fmt.Errorf("arkea: derived inquiry goal %q requires a normalized hypothesis ID and rationale", goal.ID)\n\t\t}\n\t\tif _, exists := byID[goal.ID]; exists {
			return fmt.Errorf("arkea: duplicate goal %q", goal.ID)
		}
		byID[goal.ID] = goal
	}
	for _, goal := range goals {
		seen := map[string]struct{}{goal.ID: {}}
		current := goal
		depth := 1
		for current.ParentID != "" {
			parent, exists := byID[current.ParentID]
			if !exists {
				return fmt.Errorf("arkea: goal %q references missing parent %q", goal.ID, current.ParentID)
			}
			if _, exists := seen[parent.ID]; exists {
				return fmt.Errorf("arkea: goal hierarchy contains a cycle")
			}
			seen[parent.ID] = struct{}{}
			depth++
			if depth > maxDepth {
				return fmt.Errorf("arkea: goal hierarchy exceeds depth budget")
			}
			current = parent
		}
	}
	return nil
}

func LoadPersistentAgentState(entity *per.Entity) (PersistentAgentState, error) {
	if entity == nil {
		return PersistentAgentState{}, fmt.Errorf("arkea: PER entity is required")
	}
	root := entity.Identity().RootCID
	raw, exists := entity.Snapshot().Data()[agentStateKey]
	if !exists {
		return PersistentAgentState{SchemaVersion: AgentStateSchemaVersion, RootCID: root}, nil
	}
	var state PersistentAgentState
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return PersistentAgentState{}, fmt.Errorf("arkea: decode persistent agent state: %w", err)
	}
	if state.SchemaVersion != AgentStateSchemaVersion || state.RootCID != root {
		return PersistentAgentState{}, fmt.Errorf("arkea: persistent agent state schema or RootCID mismatch")
	}
	if err := validatePersistentAgentState(state); err != nil {
		return PersistentAgentState{}, err
	}
	return clonePersistentAgentState(state), nil
}

// CommitPersistentAgentState persists the descriptor through PER's sole
// RequestTransition path. PER independently checks authority and version.
func CommitPersistentAgentState(ctx context.Context, entity *per.Entity, actorID, capability string, expectedVersion uint64, state PersistentAgentState) error {
	if ctx == nil || entity == nil || strings.TrimSpace(actorID) == "" || strings.TrimSpace(capability) == "" {
		return fmt.Errorf("arkea: invalid persistent agent commit request")
	}
	if state.SchemaVersion == 0 {
		state.SchemaVersion = AgentStateSchemaVersion
	}
	if state.RootCID == "" {
		state.RootCID = entity.Identity().RootCID
	}
	if state.RootCID != entity.Identity().RootCID {
		return fmt.Errorf("arkea: agent state RootCID mismatch")
	}
	if state.LastDecision != nil && state.LastDecision.ObservedVersion != expectedVersion {
		return fmt.Errorf("arkea: agent decision was planned against a different PER version")
	}
	if err := validatePersistentAgentState(state); err != nil {
		return err
	}
	payload, err := json.Marshal(state)
	if err != nil {
		return err
	}
	_, err = entity.RequestTransition(ctx, per.TransitionRequest{
		ID:      fmt.Sprintf("arkea-agent:%s:state:%d", state.RootCID, expectedVersion+1),
		ActorID: actorID, Capability: capability, ExpectedVersion: expectedVersion,
		Operation: agentStateOperation{payload: string(payload)},
	})
	return err
}

func validatePersistentAgentState(state PersistentAgentState) error {
	if state.SchemaVersion != AgentStateSchemaVersion || state.RootCID == "" {
		return fmt.Errorf("arkea: invalid persistent agent state identity or schema")
	}
	if err := validateAgentGoals(state.Goals, 32); err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(state.Capabilities))
	for _, capability := range state.Capabilities {
		if strings.TrimSpace(capability.ID) == "" || strings.TrimSpace(capability.Description) == "" {
			return fmt.Errorf("arkea: invalid persistent capability")
		}
		if _, exists := seen[capability.ID]; exists {
			return fmt.Errorf("arkea: duplicate persistent capability %q", capability.ID)
		}
		seen[capability.ID] = struct{}{}
	}
	if state.LastDecision != nil {
		if state.LastDecision.RootCID != state.RootCID || state.LastDecision.Proposal.ID == "" {
			return fmt.Errorf("arkea: invalid last agent decision binding")
		}
		goalFound, capabilityFound := false, false
		for _, goal := range state.Goals {
			if goal.ID == state.LastDecision.Proposal.GoalID && goal.Status == AgentGoalActive {
				goalFound = true
			}
		}
		for _, capability := range state.Capabilities {
			if capability.ID == state.LastDecision.Proposal.CapabilityID {
				capabilityFound = true
			}
		}
		if !goalFound || !capabilityFound {
			return fmt.Errorf("arkea: last decision references an unavailable goal or capability")
		}
	}
	return nil
}

func cloneAgentContext(input AgentContext) AgentContext {
	input.Goals = append([]AgentGoal(nil), input.Goals...)
	input.Capabilities = append([]AgentCapability(nil), input.Capabilities...)
	input.Observations = cloneFacts(input.Observations)
	return input
}

func clonePersistentAgentState(state PersistentAgentState) PersistentAgentState {
	state.Goals = append([]AgentGoal(nil), state.Goals...)
	state.Capabilities = append([]AgentCapability(nil), state.Capabilities...)
	if state.LastDecision != nil {
		decision := *state.LastDecision
		state.LastDecision = &decision
	}
	return state
}
