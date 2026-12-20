package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/yecharlot/PrismaTec-PER/arkea"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const ProtocolVersion = "2025-11-25"
const ServerName = "arkea-per"
const ServerVersion = "0.1.0"

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolCall struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// Server exposes bounded ARKEA operations over MCP. It has no PER mutation
// tool: external models can inspect, reason, and propose, never commit authority.
// ContributionAssessor is trusted local code. MCP callers cannot provide their
// own assessments or install an assessor through the protocol.
type ContributionAssessor func(context.Context, arkea.Contribution) (uint64, []arkea.DimensionAssessment, error)

type CooperationStore interface {
	SubmitContribution(arkea.ContributionInput, time.Time) (arkea.Contribution, error)
	EvaluateContribution(string, uint64, []arkea.DimensionAssessment, time.Time) (arkea.Contribution, error)
	GetContribution(string) (arkea.Contribution, bool)
	ProposeIntegration(string) (arkea.IntegrationProposal, error)
}

// ResearchPlanner is trusted local wiring. It resolves a committed inquiry and
// uses locally discovered MCP capabilities and grants; callers provide only its ID.
type ResearchPlanner interface {
	PlanResearch(questionID string) (ToolResearchPlan, error)
}

type ArgumentProposer interface {
	ProposeArguments(questionID string) (ToolArgumentProposal, error)
}

type Server struct {
	cooperation      CooperationStore
	assessor         ContributionAssessor
	researchPlanner  ResearchPlanner
	argumentProposer ArgumentProposer
	recursivePlanner RecursiveDecompositionPlanner
}

func NewServer() *Server {
	return NewServerWithAssessor(nil)
}

func NewServerWithAssessor(assessor ContributionAssessor) *Server {
	protocol, _ := arkea.NewCooperativeProtocol(4096)
	return NewServerWithCooperation(protocol, assessor)
}

// NewServerWithCooperation injects the ACIP ledger. A PER-backed implementation
// persists every state change through RequestTransition; external MCP callers
// still cannot supply assessments or commit PER transitions.
func NewServerWithCooperation(protocol CooperationStore, assessor ContributionAssessor) *Server {
	return NewServerWithCooperationAndResearchPlanner(protocol, assessor, nil)
}

// NewServerWithResearchPlanner exposes planning only when trusted local wiring
// supplies a resolver backed by committed inquiry state and local MCP grants.
func NewServerWithResearchPlanner(planner ResearchPlanner) *Server {
	return NewServerWithCooperationAndResearchPlanner(nil, nil, planner)
}

func NewServerWithCooperationAndResearchPlanner(protocol CooperationStore, assessor ContributionAssessor, planner ResearchPlanner) *Server {
	return NewServerWithPlanners(protocol, assessor, planner, nil)
}

// NewServerWithPlanners wires trusted local planners. MCP requests never supply
// graph ownership, PER version, or authority; recursive planning remains read-only.
func NewServerWithPlanners(protocol CooperationStore, assessor ContributionAssessor, planner ResearchPlanner, recursivePlanner RecursiveDecompositionPlanner) *Server {
	server := &Server{cooperation: protocol, assessor: assessor, researchPlanner: planner, recursivePlanner: recursivePlanner}
	if proposer, ok := planner.(ArgumentProposer); ok {
		server.argumentProposer = proposer
	}
	return server
}

func NewServerWithRecursiveDecompositionPlanner(planner RecursiveDecompositionPlanner) *Server {
	return NewServerWithPlanners(nil, nil, nil, planner)
}

// Serve implements MCP's newline-delimited stdio JSON-RPC transport.
func (s *Server) Serve(ctx context.Context, input io.Reader, output io.Writer) error {
	if ctx == nil || input == nil || output == nil {
		return fmt.Errorf("arkea MCP: context, input and output are required")
	}
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 4*1024*1024)
	writer := bufio.NewWriter(output)
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		line := append([]byte(nil), scanner.Bytes()...)
		var req request
		if err := json.Unmarshal(line, &req); err != nil {
			if err := writeResponse(writer, response{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "Parse error"}}); err != nil {
				return err
			}
			continue
		}
		if req.JSONRPC != "2.0" || req.Method == "" {
			if len(req.ID) > 0 {
				if err := writeResponse(writer, response{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32600, Message: "Invalid request"}}); err != nil {
					return err
				}
			}
			continue
		}
		result, rpcErr := s.dispatch(ctx, req.Method, req.Params)
		// Notifications intentionally receive no response.
		if len(req.ID) == 0 {
			continue
		}
		resp := response{JSONRPC: "2.0", ID: req.ID, Result: result, Error: rpcErr}
		if err := writeResponse(writer, resp); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return writer.Flush()
}

func (s *Server) dispatch(ctx context.Context, method string, params json.RawMessage) (any, *rpcError) {
	switch method {
	case "initialize":
		return map[string]any{
			"protocolVersion": ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": ServerName, "version": ServerVersion},
			"instructions":    "ARKEA reasons and proposes. PER alone controls identity, persistence, custody and committed transitions.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": toolDefinitions()}, nil
	case "tools/call":
		var call toolCall
		if err := json.Unmarshal(params, &call); err != nil {
			return nil, &rpcError{Code: -32602, Message: "Invalid tool arguments"}
		}
		return s.callTool(ctx, call)
	default:
		return nil, &rpcError{Code: -32601, Message: "Method not found"}
	}
}

func toolDefinitions() []map[string]any {
	return []map[string]any{
		{"name": "arkea.describe", "description": "Describe ARKEA's bounded capabilities and authority boundary.", "inputSchema": objectSchema(map[string]any{})},
		{"name": "arkea.reason", "description": "Run bounded relational reasoning over explicit facts and rules. Does not mutate PER.", "inputSchema": objectSchema(map[string]any{"request": map[string]any{"type": "object"}})},
		{"name": "arkea.interpret", "description": "Interpret supported Spanish or English declarative text into semantic assertions; unsupported clauses remain unresolved and assertions remain factually indeterminate.", "inputSchema": objectSchema(map[string]any{"text": map[string]any{"type": "string"}, "language": map[string]any{"type": "string"}, "evidence_cids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}})},
		{"name": "arkea.discover_rules", "description": "Induce bounded transitivity rule hypotheses from observed relational chains. Hypotheses remain indeterminate unless contradicted and are never auto-installed.", "inputSchema": objectSchema(map[string]any{"facts": map[string]any{"type": "array", "items": map[string]any{"type": "object"}}, "options": map[string]any{"type": "object"}})},
		{"name": "arkea.discover_compositions", "description": "Induce bounded cross-predicate Horn hypotheses p(x,y) AND q(y,z) => r(x,z) from observed paths and observed endpoint relations. Missing conclusions are not treated as false; hypotheses are never auto-installed.", "inputSchema": objectSchema(map[string]any{"facts": map[string]any{"type": "array", "items": map[string]any{"type": "object"}}, "options": map[string]any{"type": "object"}})},
		{"name": "arkea.reassess_hypothesis", "description": "Reassess one cross-predicate composition hypothesis with new provenance-bearing observations. Only explicit True observations add support; explicit False conclusions can add counterexamples; Indeterminate remains non-supporting. Pure evaluation; no PER mutation.", "inputSchema": objectSchema(map[string]any{"hypothesis": map[string]any{"type": "object"}, "observations": map[string]any{"type": "array", "items": map[string]any{"type": "object"}}})},
		{"name": "arkea.plan_active_inquiries", "description": "Plan bounded observations to test missing predictions and actively seek counterexamples to already observed predictions. Questions preserve provenance; no experiment is executed and no PER state is changed.", "inputSchema": objectSchema(map[string]any{"hypotheses": map[string]any{"type": "array", "items": map[string]any{"type": "object"}}, "facts": map[string]any{"type": "array", "items": map[string]any{"type": "object"}}, "max_questions": map[string]any{"type": "integer"}})},
		{"name": "arkea.plan_mcp_research", "description": "Match one committed inquiry to locally discovered MCP capabilities and explicit local grants. Returns a reviewable plan only; never invokes external tools.", "inputSchema": objectSchema(map[string]any{"question_id": map[string]any{"type": "string"}})},
		{"name": "arkea.propose_mcp_arguments", "description": "Create a conservative argument proposal from exact canonical fields of one committed PER inquiry. Missing values remain unresolved; this tool never invokes the remote MCP capability.", "inputSchema": objectSchema(map[string]any{"question_id": map[string]any{"type": "string"}})},
		{"name": "arkea.plan_recursive_abstraction", "description": "Plan a bounded recursive decomposition from the locally committed PER intellectual graph. Returns proposals and unresolved frontiers only; does not persist, validate semantic truth, create entities, or execute tools.", "inputSchema": objectSchema(map[string]any{"need": map[string]any{"type": "object"}, "options": map[string]any{"type": "object"}})},
		{"name": "arkea.specialize_and_reason", "description": "Compile an uncontradicted discovered transitivity hypothesis into a bounded executable engine and run it against a supplied PER-scoped fact set. The hypothesis remains indeterminate and no PER state is mutated.", "inputSchema": objectSchema(map[string]any{"discovered_rule": map[string]any{"type": "object"}, "source_capabilities": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "specialization_options": map[string]any{"type": "object"}, "root_cid": map[string]any{"type": "string"}, "version": map[string]any{"type": "integer"}, "facts": map[string]any{"type": "array", "items": map[string]any{"type": "object"}}, "reasoning_options": map[string]any{"type": "object"}})},
		{"name": "arkea.specialize_composition_and_reason", "description": "Compile an uncontradicted cross-predicate binary composition hypothesis into a bounded executable engine and run it against new PER-scoped facts. The hypothesis remains indeterminate and no PER state is mutated.", "inputSchema": objectSchema(map[string]any{"hypothesis": map[string]any{"type": "object"}, "source_capabilities": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}, "specialization_options": map[string]any{"type": "object"}, "root_cid": map[string]any{"type": "string"}, "version": map[string]any{"type": "integer"}, "facts": map[string]any{"type": "array", "items": map[string]any{"type": "object"}}, "reasoning_options": map[string]any{"type": "object"}})},
		{"name": "arkea.generate_candidate", "description": "Propose a validated provisional abstraction candidate. Does not create a PER entity or grant authority.", "inputSchema": objectSchema(map[string]any{"request": map[string]any{"type": "object"}})},
		{"name": "arkea.select_engine", "description": "Select a registered intellectual engine only when its declared contract exactly satisfies the requested nature, inputs, outputs, and capabilities.", "inputSchema": objectSchema(map[string]any{"need": map[string]any{"type": "object"}, "engines": map[string]any{"type": "array", "items": map[string]any{"type": "object"}}})},
		{"name": "arkea.submit_contribution", "description": "Receive an external model contribution as untrusted claims with separately declared evidence references. Does not incorporate knowledge.", "inputSchema": objectSchema(map[string]any{"contribution": map[string]any{"type": "object"}})},
		{"name": "arkea.evaluate_contribution", "description": "Ask ARKEA's configured trusted local assessor to evaluate a contribution. The MCP caller cannot supply or approve assessments.", "inputSchema": objectSchema(map[string]any{"contribution_id": map[string]any{"type": "string"}})},
		{"name": "arkea.get_contribution", "description": "Read the state and provenance of a received contribution.", "inputSchema": objectSchema(map[string]any{"contribution_id": map[string]any{"type": "string"}})},
		{"name": "arkea.propose_integration", "description": "Create a reviewable integration proposal for PER from an accepted contribution. Does not commit a transition.", "inputSchema": objectSchema(map[string]any{"contribution_id": map[string]any{"type": "string"}})},
	}
}
func objectSchema(properties map[string]any) map[string]any {
	return map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
}

func (s *Server) callTool(ctx context.Context, call toolCall) (any, *rpcError) {
	var value any
	switch call.Name {
	case "arkea.describe":
		value = map[string]any{
			"name": "ARKEA", "kind": "PER-native recursive intellectual architecture", "isLLM": false,
			"operations": []string{"bounded relational reasoning", "native bounded Spanish/English semantic interpretation", "inductive transitivity and cross-predicate composition-rule hypothesis discovery", "plan active prediction tests and counterexample searches", "reassess hypotheses with provenance-bearing observations", "specialize discovered transitivity hypotheses into executable engines", "specialize discovered cross-predicate compositions into executable engines", "validated abstraction-candidate generation", "intellectual-engine contract selection", "receive and evaluate external contributions", "propose PER-reviewed integration", "plan MCP research and create conservative argument proposals", "plan bounded recursive abstractions from the locally committed intellectual graph"},
			"limits":     []string{"native language interpretation is limited to a declared Spanish/English declarative grammar; unrestricted language understanding is not implemented", "rule induction discovers transitivity and bounded binary relational-composition hypotheses; arbitrary rule families and higher-arity rules are not yet supported", "specialization compiles only supported binary transitivity hypotheses into an executable bounded reasoning engine; it does not synthesize arbitrary source code or establish the hypothesis as true", "composition specialization supports only validated binary cross-predicate rules with complete example provenance; it does not establish their truth or authenticate external evidence", "active inquiry planning proposes bounded observations only; it does not execute experiments, authenticate observations, or update PER", "hypothesis reassessment evaluates supplied observations but does not authenticate their sources, persist learning, or change PER state", "MCP argument proposals copy only exact canonical fields from committed inquiries; proposals are not persisted, reviewed, or executable", "recursive abstraction MCP planning reads a trusted local PER graph and returns bounded proposals only; it does not persist or promote them", "no PER entity mutation or custody transfer through MCP", "no contribution evidence authentication by default", "no trusted contribution assessor is configured by default", "the default constructor uses a bounded in-memory ledger; persistence requires an injected PER-backed store", "no general-intelligence claim"},
			"authority":  "PER exclusively owns identity, persistence, custody and committed transitions",
		}
	case "arkea.interpret":
		var args struct {
			Text         string   `json:"text"`
			Language     string   `json:"language"`
			EvidenceCIDs []string `json:"evidence_cids"`
		}
		if err := decodeArguments(call.Arguments, &args); err != nil {
			return toolError(err), nil
		}
		result, err := arkea.InterpretLanguage(args.Text, args.Language, args.EvidenceCIDs)
		if err != nil {
			return toolError(err), nil
		}
		value = result
	case "arkea.discover_rules":
		var args struct {
			Facts   []arkea.ReasoningFact      `json:"facts"`
			Options arkea.RuleDiscoveryOptions `json:"options"`
		}
		if err := decodeArguments(call.Arguments, &args); err != nil {
			return toolError(err), nil
		}
		result, err := arkea.DiscoverRules(args.Facts, args.Options)
		if err != nil {
			return toolError(err), nil
		}
		value = result
	case "arkea.discover_compositions":
		var args struct {
			Facts   []arkea.ReasoningFact      `json:"facts"`
			Options arkea.RuleDiscoveryOptions `json:"options"`
		}
		if err := decodeArguments(call.Arguments, &args); err != nil {
			return toolError(err), nil
		}
		result, err := arkea.DiscoverCompositions(args.Facts, args.Options)
		if err != nil {
			return toolError(err), nil
		}
		value = result
	case "arkea.reassess_hypothesis":
		var args struct {
			Hypothesis   arkea.CompositionHypothesis `json:"hypothesis"`
			Observations []arkea.ReasoningFact       `json:"observations"`
		}
		if err := decodeArguments(call.Arguments, &args); err != nil {
			return toolError(err), nil
		}
		result, err := arkea.ReassessCompositionHypothesis(args.Hypothesis, args.Observations)
		if err != nil {
			return toolError(err), nil
		}
		value = result
	case "arkea.plan_mcp_research":
		if s.researchPlanner == nil {
			return toolError(fmt.Errorf("trusted local MCP research planner is not configured")), nil
		}
		var args struct {
			QuestionID string `json:"question_id"`
		}
		if err := decodeArguments(call.Arguments, &args); err != nil {
			return toolError(err), nil
		}
		if strings.TrimSpace(args.QuestionID) == "" {
			return toolError(fmt.Errorf("question_id is required")), nil
		}
		result, err := s.researchPlanner.PlanResearch(args.QuestionID)
		if err != nil {
			return toolError(err), nil
		}
		value = result
	case "arkea.plan_recursive_abstraction":
		if s.recursivePlanner == nil {
			return toolError(fmt.Errorf("trusted local PER recursive decomposition planner is not configured")), nil
		}
		var args struct {
			Need    arkea.IntellectualNeed                   `json:"need"`
			Options arkea.GraphRecursiveDecompositionOptions `json:"options"`
		}
		if err := decodeArguments(call.Arguments, &args); err != nil {
			return toolError(err), nil
		}
		if strings.TrimSpace(args.Need.ID) == "" || strings.TrimSpace(args.Need.Problem) == "" || strings.TrimSpace(args.Need.RequiredOutcome) == "" {
			return toolError(fmt.Errorf("need id, problem, and required_outcome are required")), nil
		}
		result, err := s.recursivePlanner.PlanRecursiveDecomposition(ctx, args.Need, args.Options)
		if err != nil {
			return toolError(err), nil
		}
		value = result
	case "arkea.propose_mcp_arguments":
		if s.argumentProposer == nil {
			return toolError(fmt.Errorf("trusted local PER-backed MCP argument proposer is not configured")), nil
		}
		var args struct {
			QuestionID string `json:"question_id"`
		}
		if err := decodeArguments(call.Arguments, &args); err != nil {
			return toolError(err), nil
		}
		if strings.TrimSpace(args.QuestionID) == "" {
			return toolError(fmt.Errorf("question_id is required")), nil
		}
		result, err := s.argumentProposer.ProposeArguments(args.QuestionID)
		if err != nil {
			return toolError(err), nil
		}
		value = result
	case "arkea.plan_active_inquiries":
		var args struct {
			Hypotheses   []arkea.CompositionHypothesis `json:"hypotheses"`
			Facts        []arkea.ReasoningFact         `json:"facts"`
			MaxQuestions int                           `json:"max_questions"`
		}
		if err := decodeArguments(call.Arguments, &args); err != nil {
			return toolError(err), nil
		}
		result, err := arkea.PlanActiveInquiries(args.Hypotheses, args.Facts, args.MaxQuestions)
		if err != nil {
			return toolError(err), nil
		}
		value = result
	case "arkea.specialize_composition_and_reason":
		var args struct {
			Hypothesis            arkea.CompositionHypothesis `json:"hypothesis"`
			SourceCapabilities    []string                    `json:"source_capabilities"`
			SpecializationOptions arkea.SpecializationOptions `json:"specialization_options"`
			RootCID               string                      `json:"root_cid"`
			Version               uint64                      `json:"version"`
			Facts                 []arkea.ReasoningFact       `json:"facts"`
			ReasoningOptions      arkea.ReasoningOptions      `json:"reasoning_options"`
		}
		if err := decodeArguments(call.Arguments, &args); err != nil {
			return toolError(err), nil
		}
		engine, err := arkea.SpecializeCompositionHypothesis(args.Hypothesis, args.SourceCapabilities, args.SpecializationOptions)
		if err != nil {
			return toolError(err), nil
		}
		result, err := engine.Execute(ctx, per.RootCID(args.RootCID), args.Version, args.Facts, args.ReasoningOptions)
		if err != nil {
			return toolError(err), nil
		}
		value = map[string]any{
			"engine_fingerprint": engine.Fingerprint(),
			"engine_descriptor":  engine.Descriptor(),
			"hypothesis_value":   engine.HypothesisValue(),
			"reasoning_result":   result,
		}
	case "arkea.specialize_and_reason":
		var args struct {
			DiscoveredRule        arkea.DiscoveredRule        `json:"discovered_rule"`
			SourceCapabilities    []string                    `json:"source_capabilities"`
			SpecializationOptions arkea.SpecializationOptions `json:"specialization_options"`
			RootCID               string                      `json:"root_cid"`
			Version               uint64                      `json:"version"`
			Facts                 []arkea.ReasoningFact       `json:"facts"`
			ReasoningOptions      arkea.ReasoningOptions      `json:"reasoning_options"`
		}
		if err := decodeArguments(call.Arguments, &args); err != nil {
			return toolError(err), nil
		}
		engine, err := arkea.SpecializeDiscoveredRule(args.DiscoveredRule, args.SourceCapabilities, args.SpecializationOptions)
		if err != nil {
			return toolError(err), nil
		}
		result, err := engine.Execute(ctx, per.RootCID(args.RootCID), args.Version, args.Facts, args.ReasoningOptions)
		if err != nil {
			return toolError(err), nil
		}
		value = map[string]any{
			"engine_fingerprint": engine.Fingerprint(),
			"engine_descriptor":  engine.Descriptor(),
			"hypothesis_value":   engine.HypothesisValue(),
			"reasoning_result":   result,
		}
	case "arkea.reason":
		var args struct {
			Request arkea.ReasoningRequest `json:"request"`
		}
		if err := decodeArguments(call.Arguments, &args); err != nil {
			return toolError(err), nil
		}
		result, err := arkea.Reason(ctx, args.Request)
		if err != nil {
			return toolError(err), nil
		}
		value = result
	case "arkea.generate_candidate":
		var args struct {
			Request arkea.CandidateRequest `json:"request"`
		}
		if err := decodeArguments(call.Arguments, &args); err != nil {
			return toolError(err), nil
		}
		result, err := arkea.GenerateCandidate(args.Request)
		if err != nil {
			return toolError(err), nil
		}
		value = result
	case "arkea.select_engine":
		var args struct {
			Need    arkea.EngineNeed         `json:"need"`
			Engines []arkea.EngineDescriptor `json:"engines"`
		}
		if err := decodeArguments(call.Arguments, &args); err != nil {
			return toolError(err), nil
		}
		result, err := arkea.SelectIntellectualEngine(args.Need, args.Engines)
		if err != nil {
			return toolError(err), nil
		}
		value = result
	case "arkea.submit_contribution":
		if s.cooperation == nil {
			return toolError(fmt.Errorf("ACIP cooperation store is not configured")), nil
		}
		var args struct {
			Contribution arkea.ContributionInput `json:"contribution"`
		}
		if err := decodeArguments(call.Arguments, &args); err != nil {
			return toolError(err), nil
		}
		result, err := s.cooperation.SubmitContribution(args.Contribution, time.Now().UTC())
		if err != nil {
			return toolError(err), nil
		}
		value = result
	case "arkea.evaluate_contribution":
		if s.cooperation == nil {
			return toolError(fmt.Errorf("ACIP cooperation store is not configured")), nil
		}
		var args struct {
			ContributionID string `json:"contribution_id"`
		}
		if err := decodeArguments(call.Arguments, &args); err != nil {
			return toolError(err), nil
		}
		if s.assessor == nil {
			return toolError(fmt.Errorf("trusted local contribution assessor is not configured; external MCP clients cannot self-approve contributions")), nil
		}
		contribution, ok := s.cooperation.GetContribution(args.ContributionID)
		if !ok {
			return toolError(fmt.Errorf("contribution not found")), nil
		}
		currentVersion, assessments, err := s.assessor(ctx, contribution)
		if err != nil {
			return toolError(err), nil
		}
		result, err := s.cooperation.EvaluateContribution(args.ContributionID, currentVersion, assessments, time.Now().UTC())
		if err != nil {
			return toolError(err), nil
		}
		value = result
	case "arkea.get_contribution":
		if s.cooperation == nil {
			return toolError(fmt.Errorf("ACIP cooperation store is not configured")), nil
		}
		var args struct {
			ContributionID string `json:"contribution_id"`
		}
		if err := decodeArguments(call.Arguments, &args); err != nil {
			return toolError(err), nil
		}
		result, ok := s.cooperation.GetContribution(args.ContributionID)
		if !ok {
			return toolError(fmt.Errorf("contribution not found")), nil
		}
		value = result
	case "arkea.propose_integration":
		if s.cooperation == nil {
			return toolError(fmt.Errorf("ACIP cooperation store is not configured")), nil
		}
		var args struct {
			ContributionID string `json:"contribution_id"`
		}
		if err := decodeArguments(call.Arguments, &args); err != nil {
			return toolError(err), nil
		}
		result, err := s.cooperation.ProposeIntegration(args.ContributionID)
		if err != nil {
			return toolError(err), nil
		}
		value = result
	default:
		return nil, &rpcError{Code: -32602, Message: "Unknown ARKEA tool"}
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return toolError(err), nil
	}
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": string(encoded)}}, "structuredContent": value, "isError": false}, nil
}

func decodeArguments(raw json.RawMessage, target any) error {
	if len(raw) == 0 {
		return fmt.Errorf("arguments are required")
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	return nil
}
func toolError(err error) map[string]any {
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": err.Error()}}, "isError": true}
}
func writeResponse(writer *bufio.Writer, value response) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if _, err := writer.Write(data); err != nil {
		return err
	}
	if err := writer.WriteByte('\n'); err != nil {
		return err
	}
	return writer.Flush()
}
