package arkea

import (
 "context"
 "encoding/json"
 "fmt"
 "sort"
 "strings"
 per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const ( AgentStateSchemaVersion = 1; agentStateKey = "arkea.agent.state.v1"; maxAgentPolicyProposals = 64 )

type AgentGoalStatus string
const (
 AgentGoalActive AgentGoalStatus = "active"
 AgentGoalSatisfied AgentGoalStatus = "satisfied"
 AgentGoalBlocked AgentGoalStatus = "blocked"
 AgentGoalAbandoned AgentGoalStatus = "abandoned"
)
type AgentGoal struct { ID string `json:"id"`; ParentID string `json:"parent_id,omitempty"`; Description string `json:"description"`; Priority int `json:"priority"`; Status AgentGoalStatus `json:"status"` }
type AgentCapability struct { ID string `json:"id"`; Description string `json:"description"` }
type AgentActionProposal struct { ID string `json:"id"`; GoalID string `json:"goal_id"`; CapabilityID string `json:"capability_id"`; Kind string `json:"kind"`; Rationale string `json:"rationale"`; Priority int `json:"priority"`; Cost uint32 `json:"cost"` }
type AgentBudget struct { MaxProposals int `json:"max_proposals"`; MaxActionCost uint32 `json:"max_action_cost"`; MaxGoalDepth int `json:"max_goal_depth"` }
type AgentContext struct { RootCID per.RootCID `json:"root_cid"`; Version uint64 `json:"version"`; Goals []AgentGoal `json:"goals"`; Capabilities []AgentCapability `json:"capabilities"`; Observations []ReasoningFact `json:"observations,omitempty"`; Budget AgentBudget `json:"budget"` }

// AgentPolicy proposes declarative actions. It cannot commit state or grant authority.
type AgentPolicy interface { Propose(context.Context, AgentContext) ([]AgentActionProposal, error) }
type AgentDecision struct { RootCID per.RootCID `json:"root_cid"`; ObservedVersion uint64 `json:"observed_version"`; Proposal AgentActionProposal `json:"proposal"`; Alternatives int `json:"alternatives"` }
type PersistentAgentState struct { SchemaVersion uint8 `json:"schema_version"`; RootCID per.RootCID `json:"root_cid"`; Goals []AgentGoal `json:"goals"`; Capabilities []AgentCapability `json:"capabilities"`; LastDecision *AgentDecision `json:"last_decision,omitempty"`; DecisionCount uint64 `json:"decision_count"` }
type agentStateOperation struct { payload string }
func (o agentStateOperation) Apply(state *per.MutableState) error { state.Set(agentStateKey,o.payload); return nil }

// PlanNextAgentAction selects one eligible proposal deterministically: priority
// descending, cost ascending, then ID. It never executes the selected proposal.
func PlanNextAgentAction(ctx context.Context, policy AgentPolicy, input AgentContext) (AgentDecision,error) {
 if ctx==nil || policy==nil || input.RootCID=="" { return AgentDecision{},fmt.Errorf("arkea: policy, context and RootCID are required") }
 if err:=validateAgentBudget(input.Budget); err!=nil { return AgentDecision{},err }
 if err:=validateAgentGoals(input.Goals,input.Budget.MaxGoalDepth); err!=nil { return AgentDecision{},err }
 goalByID:=make(map[string]AgentGoal,len(input.Goals)); for _,g:=range input.Goals { goalByID[g.ID]=g }
 caps:=make(map[string]struct{},len(input.Capabilities))
 for _,c:=range input.Capabilities { id:=strings.TrimSpace(c.ID); if id==""||strings.TrimSpace(c.Description)=="" { return AgentDecision{},fmt.Errorf("arkea: capability requires ID and description") }; if _,ok:=caps[id];ok{return AgentDecision{},fmt.Errorf("arkea: duplicate capability %q",id)}; caps[id]=struct{}{} }
 input=cloneAgentContext(input)
 proposals,err:=policy.Propose(ctx,input); if err!=nil{return AgentDecision{},fmt.Errorf("arkea: agent policy: %w",err)}
 if len(proposals)>input.Budget.MaxProposals||len(proposals)>maxAgentPolicyProposals{return AgentDecision{},fmt.Errorf("arkea: policy proposal count exceeds budget")}
 seen:=make(map[string]struct{},len(proposals)); eligible:=make([]AgentActionProposal,0,len(proposals))
 for _,p:=range proposals {
  if strings.TrimSpace(p.ID)==""||strings.TrimSpace(p.GoalID)==""||strings.TrimSpace(p.CapabilityID)==""||strings.TrimSpace(p.Kind)==""||strings.TrimSpace(p.Rationale)==""||p.Cost==0{return AgentDecision{},fmt.Errorf("arkea: malformed action proposal")}
  if _,ok:=seen[p.ID];ok{return AgentDecision{},fmt.Errorf("arkea: duplicate action proposal %q",p.ID)}; seen[p.ID]=struct{}{}
  g,ok:=goalByID[p.GoalID]; if !ok||g.Status!=AgentGoalActive{continue}
  if _,ok:=caps[p.CapabilityID];!ok{continue}; if p.Cost>input.Budget.MaxActionCost{continue}
  eligible=append(eligible,p)
 }
 if len(eligible)==0{return AgentDecision{},fmt.Errorf("arkea: policy produced no eligible action")}
 sort.Slice(eligible,func(i,j int)bool{if eligible[i].Priority!=eligible[j].Priority{return eligible[i].Priority>eligible[j].Priority};if eligible[i].Cost!=eligible[j].Cost{return eligible[i].Cost<eligible[j].Cost};return eligible[i].ID<eligible[j].ID})
 return AgentDecision{RootCID:input.RootCID,ObservedVersion:input.Version,Proposal:eligible[0],Alternatives:len(eligible)-1},nil
}
func validateAgentBudget(b AgentBudget)error{if b.MaxProposals<1||b.MaxProposals>maxAgentPolicyProposals||b.MaxActionCost==0||b.MaxGoalDepth<1||b.MaxGoalDepth>32{return fmt.Errorf("arkea: invalid agent budget (proposals 1..64, positive action cost, goal depth 1..32 required)")};return nil}
func validateAgentGoals(goals []AgentGoal,maxDepth int)error{
 if len(goals)>4096{return fmt.Errorf("arkea: goal count exceeds limit")}; byID:=make(map[string]AgentGoal,len(goals))
 for _,g:=range goals{if strings.TrimSpace(g.ID)==""||strings.TrimSpace(g.Description)==""{return fmt.Errorf("arkea: goal requires ID and description")};switch g.Status{case AgentGoalActive,AgentGoalSatisfied,AgentGoalBlocked,AgentGoalAbandoned:default:return fmt.Errorf("arkea: invalid status for goal %q",g.ID)};if _,ok:=byID[g.ID];ok{return fmt.Errorf("arkea: duplicate goal %q",g.ID)};byID[g.ID]=g}
 for _,g:=range goals{seen:=map[string]struct{}{g.ID:{}};cur:=g;depth:=1;for cur.ParentID!=""{parent,ok:=byID[cur.ParentID];if !ok{return fmt.Errorf("arkea: goal %q references missing parent %q",g.ID,cur.ParentID)};if _,ok:=seen[parent.ID];ok{return fmt.Errorf("arkea: goal hierarchy contains a cycle")};seen[parent.ID]=struct{}{};depth++;if depth>maxDepth{return fmt.Errorf("arkea: goal hierarchy exceeds depth budget")};cur=parent}}
 return nil
}
func LoadPersistentAgentState(entity *per.Entity)(PersistentAgentState,error){
 if entity==nil{return PersistentAgentState{},fmt.Errorf("arkea: PER entity is required")};root:=entity.Identity().RootCID;raw,ok:=entity.Snapshot().Data()[agentStateKey]
 if !ok{return PersistentAgentState{SchemaVersion:AgentStateSchemaVersion,RootCID:root},nil}
 var state PersistentAgentState;if err:=json.Unmarshal([]byte(raw),&state);err!=nil{return PersistentAgentState{},fmt.Errorf("arkea: decode persistent agent state: %w",err)}
 if state.SchemaVersion!=AgentStateSchemaVersion||state.RootCID!=root{return PersistentAgentState{},fmt.Errorf("arkea: persistent agent state schema or RootCID mismatch")}
 if err:=validatePersistentAgentState(state);err!=nil{return PersistentAgentState{},err};return clonePersistentAgentState(state),nil
}
// CommitPersistentAgentState is the only persistence entry point in this API;
// PER independently checks actor, capability, expected version and invariants.
func CommitPersistentAgentState(ctx context.Context,entity *per.Entity,actorID,capability string,expectedVersion uint64,state PersistentAgentState)error{
 if ctx==nil||entity==nil||strings.TrimSpace(actorID)==""||strings.TrimSpace(capability)==""{return fmt.Errorf("arkea: invalid persistent agent commit request")}
 if state.SchemaVersion==0{state.SchemaVersion=AgentStateSchemaVersion};if state.RootCID==""{state.RootCID=entity.Identity().RootCID};if state.RootCID!=entity.Identity().RootCID{return fmt.Errorf("arkea: agent state RootCID mismatch")}
 if err:=validatePersistentAgentState(state);err!=nil{return err};payload,err:=json.Marshal(state);if err!=nil{return err}
 _,err=entity.RequestTransition(ctx,per.TransitionRequest{ID:fmt.Sprintf("arkea-agent:%s:state:%d",state.RootCID,expectedVersion+1),ActorID:actorID,Capability:capability,ExpectedVersion:expectedVersion,Operation:agentStateOperation{payload:string(payload)}});return err
}
func validatePersistentAgentState(s PersistentAgentState)error{
 if s.SchemaVersion!=AgentStateSchemaVersion||s.RootCID==""{return fmt.Errorf("arkea: invalid persistent agent state identity or schema")}
 if err:=validateAgentGoals(s.Goals,32);err!=nil{return err};seen:=make(map[string]struct{},len(s.Capabilities))
 for _,c:=range s.Capabilities{if strings.TrimSpace(c.ID)==""||strings.TrimSpace(c.Description)==""{return fmt.Errorf("arkea: invalid persistent capability")};if _,ok:=seen[c.ID];ok{return fmt.Errorf("arkea: duplicate persistent capability %q",c.ID)};seen[c.ID]=struct{}{}}
 if s.LastDecision!=nil&&(s.LastDecision.RootCID!=s.RootCID||s.LastDecision.Proposal.ID==""){return fmt.Errorf("arkea: invalid last agent decision binding")};return nil
}
func cloneAgentContext(c AgentContext)AgentContext{c.Goals=append([]AgentGoal(nil),c.Goals...);c.Capabilities=append([]AgentCapability(nil),c.Capabilities...);c.Observations=cloneFacts(c.Observations);return c}
func clonePersistentAgentState(s PersistentAgentState)PersistentAgentState{s.Goals=append([]AgentGoal(nil),s.Goals...);s.Capabilities=append([]AgentCapability(nil),s.Capabilities...);if s.LastDecision!=nil{d:=*s.LastDecision;s.LastDecision=&d};return s}
