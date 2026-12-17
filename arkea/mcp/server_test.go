package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/yecharlot/PrismaTec-PER/arkea"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestServeInitializesAndListsTools(t *testing.T) {
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
	}, "\n")
	var output bytes.Buffer
	if err := NewServer().Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("responses=%d, want initialize and tools/list", len(lines))
	}
	var init map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &init); err != nil {
		t.Fatal(err)
	}
	result := init["result"].(map[string]any)
	if result["protocolVersion"] != ProtocolVersion {
		t.Fatalf("unexpected protocol: %v", result["protocolVersion"])
	}
	var listed map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &listed); err != nil {
		t.Fatal(err)
	}
	tools := listed["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 18 {
		t.Fatalf("tools=%d, want 18 tools including recursive abstraction planning", len(tools))
	}
	for _, raw := range tools {
		name := raw.(map[string]any)["name"].(string)
		if strings.Contains(name, "commit") || strings.Contains(name, "custody") {
			t.Fatalf("unsafe authority tool exposed: %s", name)
		}
	}
}

type fixedResearchPlanner struct {
	calledWith string
	plan       ToolResearchPlan
}

func (p *fixedResearchPlanner) PlanResearch(questionID string) (ToolResearchPlan, error) {
	p.calledWith = questionID
	return p.plan, nil
}

func TestMCPResearchPlanningRequiresTrustedLocalPlanner(t *testing.T) {
	input := `{"jsonrpc":"2.0","id":71,"method":"tools/call","params":{"name":"arkea.plan_mcp_research","arguments":{"question_id":"inquiry-1"}}}`
	var output bytes.Buffer
	if err := NewServer().Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
		t.Fatal(err)
	}
	result := response["result"].(map[string]any)
	if result["isError"] != true {
		t.Fatalf("planner should fail closed when not configured: %+v", result)
	}
	message := result["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(message, "trusted local MCP research planner is not configured") {
		t.Fatalf("unexpected error: %s", message)
	}
}

func TestMCPResearchPlanningUsesOnlyCommittedInquiryIdentifier(t *testing.T) {
	plan := ToolResearchPlan{
		ID: "plan-digest", QuestionID: "inquiry-1", Decision: "candidate-selected",
		Reason: "one locally granted capability matched", RequiresReview: true,
		Selected: &ResearchCandidate{ServerID: "inventory", ToolName: "lookup", Granted: true, Score: 5},
	}
	planner := &fixedResearchPlanner{plan: plan}
	server := NewServerWithResearchPlanner(planner)
	input := `{"jsonrpc":"2.0","id":72,"method":"tools/call","params":{"name":"arkea.plan_mcp_research","arguments":{"question_id":"inquiry-1"}}}`
	var output bytes.Buffer
	if err := server.Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
		t.Fatal(err)
	}
	result := response["result"].(map[string]any)
	if result["isError"] != false {
		t.Fatalf("planning failed: %+v", result)
	}
	structured := result["structuredContent"].(map[string]any)
	if structured["decision"] != "candidate-selected" || structured["requires_review"] != true {
		t.Fatalf("unexpected plan returned over MCP: %+v", structured)
	}
	if planner.calledWith != "inquiry-1" {
		t.Fatalf("planner received unexpected inquiry identifier: %q", planner.calledWith)
	}
	if structured["selected"].(map[string]any)["granted"] != true {
		t.Fatalf("local grant metadata was not preserved: %+v", structured)
	}
}

func TestMCPResearchPlanningRejectsMissingQuestionID(t *testing.T) {
	input := `{"jsonrpc":"2.0","id":73,"method":"tools/call","params":{"name":"arkea.plan_mcp_research","arguments":{"question_id":" "}}}`
	var output bytes.Buffer
	server := NewServerWithResearchPlanner(&fixedResearchPlanner{})
	if err := server.Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
		t.Fatal(err)
	}
	result := response["result"].(map[string]any)
	if result["isError"] != true {
		t.Fatalf("empty question identifier was accepted: %+v", result)
	}
}

func TestCallDescribeReturnsAuthorityBoundary(t *testing.T) {
	input := `{"jsonrpc":"2.0","id":"d","method":"tools/call","params":{"name":"arkea.describe","arguments":{}}}`
	var output bytes.Buffer
	if err := NewServer().Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
		t.Fatal(err)
	}
	content := response["result"].(map[string]any)["structuredContent"].(map[string]any)
	if content["isLLM"] != false || content["authority"] == "" {
		t.Fatalf("unexpected description: %+v", content)
	}
}

func TestUnknownToolIsRejected(t *testing.T) {
	input := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"per.commit","arguments":{}}}`
	var output bytes.Buffer
	if err := NewServer().Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
		t.Fatal(err)
	}
	if response["error"] == nil {
		t.Fatal("unknown tool was not rejected")
	}
}

func TestCallInterpretAndDiscoverRulesOverMCP(t *testing.T) {
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":31,"method":"tools/call","params":{"name":"arkea.interpret","arguments":{"text":"La luz es buena.","language":"es","evidence_cids":["e:light"]}}}`,
		`{"jsonrpc":"2.0","id":32,"method":"tools/call","params":{"name":"arkea.discover_rules","arguments":{"facts":[{"statement":{"subject":"a","predicate":"linked","object":"b"},"value":1},{"statement":{"subject":"b","predicate":"linked","object":"c"},"value":1},{"statement":{"subject":"d","predicate":"linked","object":"e"},"value":1},{"statement":{"subject":"e","predicate":"linked","object":"f"},"value":1}],"options":{"min_support":2,"max_candidates":10}}}}`,
	}, "\n")
	var output bytes.Buffer
	if err := NewServer().Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("responses=%d", len(lines))
	}
	var interpreted, discovered map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &interpreted); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(lines[1]), &discovered); err != nil {
		t.Fatal(err)
	}
	semantic := interpreted["result"].(map[string]any)["structuredContent"].(map[string]any)
	if semantic["complete"] != true {
		t.Fatalf("interpretation incomplete: %+v", semantic)
	}
	assertions := semantic["assertions"].([]any)
	if assertions[0].(map[string]any)["value"] != float64(2) {
		t.Fatalf("semantic parsing asserted truth: %+v", assertions[0])
	}
	rules := discovered["result"].(map[string]any)["structuredContent"].([]any)
	if len(rules) != 1 || rules[0].(map[string]any)["status"] != "indeterminate" {
		t.Fatalf("unexpected induction: %+v", rules)
	}
}

func TestCallReasonRunsBoundedARKEAEngine(t *testing.T) {
	input := `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"arkea.reason","arguments":{"request":{"root_cid":"root:mcp-test","observed_version":2,"facts":[{"statement":{"subject":"a","predicate":"knows","object":"b"},"value":1}],"rules":[],"options":{"max_rounds":2,"max_derivations":10,"max_evaluations":20}}}}}`
	var output bytes.Buffer
	if err := NewServer().Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
		t.Fatal(err)
	}
	result := response["result"].(map[string]any)
	if result["isError"] != false {
		t.Fatalf("reason tool returned error: %+v", result)
	}
	structured := result["structuredContent"].(map[string]any)
	if structured["root_cid"] != "root:mcp-test" {
		t.Fatalf("wrong reasoning scope: %+v", structured)
	}
}

func TestCallSelectEngineChecksDeclaredContract(t *testing.T) {
	input := `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"arkea.select_engine","arguments":{"need":{"nature":"relational-inference","required_capabilities":["horn"],"available_inputs":["facts"],"required_outputs":["derivations"]},"engines":[{"id":"horn-v1","version":1,"nature":"relational-inference","capabilities":["horn"],"required_inputs":["facts"],"produces":["derivations"],"constraints":[],"evidence_cids":["evidence:engine"]}]}}}`
	var output bytes.Buffer
	if err := NewServer().Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
		t.Fatal(err)
	}
	result := response["result"].(map[string]any)["structuredContent"].(map[string]any)
	if result["eligible"] != true {
		t.Fatalf("compatible engine was not selected: %+v", result)
	}
}

func TestMCPContributionLifecycleKeepsPERAuthoritySeparate(t *testing.T) {
	server := NewServer()
	input := `{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"arkea.submit_contribution","arguments":{"contribution":{"origin":{"provider":"test-provider","model":"test-model"},"parent_root_cid":"root:mcp-coop","parent_version":3,"claims":[{"statement":{"subject":"x","predicate":"relates-to","object":"y"},"value":1}]}}}}`
	var output bytes.Buffer
	if err := server.Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
		t.Fatal(err)
	}
	result := response["result"].(map[string]any)
	if result["isError"] != false {
		t.Fatalf("submit failed: %+v", result)
	}
	item := result["structuredContent"].(map[string]any)
	if item["status"] != "received" {
		t.Fatalf("unexpected status: %+v", item)
	}
	if item["evidence_cids"] != nil {
		t.Fatalf("model claim was converted to evidence: %+v", item)
	}
	if item["id"] == nil {
		t.Fatal("missing contribution ID")
	}
}

func TestMCPCallerCannotSelfApproveContribution(t *testing.T) {
	input := `{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"arkea.evaluate_contribution","arguments":{"contribution_id":"untrusted"}}}`
	var output bytes.Buffer
	if err := NewServer().Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
		t.Fatal(err)
	}
	result := response["result"].(map[string]any)
	if result["isError"] != true {
		t.Fatalf("untrusted caller was allowed to self-approve: %+v", result)
	}
	message := result["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(message, "trusted local contribution assessor is not configured") {
		t.Fatalf("unexpected denial reason: %s", message)
	}
}

func TestConfiguredTrustedAssessorOwnsValidationAndParentVersion(t *testing.T) {
	assessorCalled := false
	server := NewServerWithAssessor(func(ctx context.Context, contribution arkea.Contribution) (uint64, []arkea.DimensionAssessment, error) {
		assessorCalled = true
		if contribution.ParentRootCID != "root:trusted" {
			t.Fatalf("unexpected contribution scope: %s", contribution.ParentRootCID)
		}
		return 7, []arkea.DimensionAssessment{
			{Dimension: arkea.DimensionInternal, Value: per.ZyrionTrue, Context: "internal", Rationale: "consistent", EvidenceCIDs: []string{"e:internal"}},
			{Dimension: arkea.DimensionRelational, Value: per.ZyrionTrue, Context: "relational", Rationale: "compatible", EvidenceCIDs: []string{"e:relational"}},
			{Dimension: arkea.DimensionExternal, Value: per.ZyrionTrue, Context: "external", Rationale: "corroborated", EvidenceCIDs: []string{"e:external"}},
		}, nil
	})
	submit := `{"jsonrpc":"2.0","id":21,"method":"tools/call","params":{"name":"arkea.submit_contribution","arguments":{"contribution":{"origin":{"provider":"provider","model":"model"},"parent_root_cid":"root:trusted","parent_version":7,"claims":[{"statement":{"subject":"a","predicate":"b","object":"c"},"value":1}]}}}}`
	var submitted bytes.Buffer
	if err := server.Serve(context.Background(), strings.NewReader(submit), &submitted); err != nil {
		t.Fatal(err)
	}
	var submitResponse map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(submitted.Bytes()), &submitResponse); err != nil {
		t.Fatal(err)
	}
	item := submitResponse["result"].(map[string]any)["structuredContent"].(map[string]any)
	id := item["id"].(string)

	evaluate := `{"jsonrpc":"2.0","id":22,"method":"tools/call","params":{"name":"arkea.evaluate_contribution","arguments":{"contribution_id":"` + id + `"}}}`
	var evaluated bytes.Buffer
	if err := server.Serve(context.Background(), strings.NewReader(evaluate), &evaluated); err != nil {
		t.Fatal(err)
	}
	var evaluateResponse map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(evaluated.Bytes()), &evaluateResponse); err != nil {
		t.Fatal(err)
	}
	result := evaluateResponse["result"].(map[string]any)
	if result["isError"] != false {
		t.Fatalf("trusted evaluation failed: %+v", result)
	}
	structured := result["structuredContent"].(map[string]any)
	if structured["status"] != "accepted" || !assessorCalled {
		t.Fatalf("trusted assessor was not authoritative: %+v", structured)
	}
}

func TestMCPCompilesAndExecutesDiscoveredRuleWithoutPromotingItsTruth(t *testing.T) {
	input := `{"jsonrpc":"2.0","id":41,"method":"tools/call","params":{"name":"arkea.specialize_and_reason","arguments":{"discovered_rule":{"candidate":{"id":"induced-transitivity:linked","premises":[{"subject":"$x","predicate":"linked","object":"$y"},{"subject":"$y","predicate":"linked","object":"$z"}],"conclusion":{"subject":"$x","predicate":"linked","object":"$z"}},"status":"indeterminate","value":2,"support":2,"examples":[{"first":{"statement":{"subject":"a","predicate":"linked","object":"b"},"value":1,"evidence_cids":["e:one"]},"second":{"statement":{"subject":"b","predicate":"linked","object":"c"},"value":1,"evidence_cids":["e:two"]},"conclusion":{"subject":"a","predicate":"linked","object":"c"}},{"first":{"statement":{"subject":"d","predicate":"linked","object":"e"},"value":1,"evidence_cids":["e:three"]},"second":{"statement":{"subject":"e","predicate":"linked","object":"f"},"value":1,"evidence_cids":["e:four"]},"conclusion":{"subject":"d","predicate":"linked","object":"f"}}],"evidence_cids":["e:one","e:two","e:three","e:four"]},"source_capabilities":["recognize-relations","evaluate-conditions"],"specialization_options":{"minimum_support":2},"root_cid":"root:mcp-specialization","version":9,"facts":[{"statement":{"subject":"u","predicate":"linked","object":"v"},"value":1,"evidence_cids":["input:1"]},{"statement":{"subject":"v","predicate":"linked","object":"w"},"value":1,"evidence_cids":["input:2"]}],"reasoning_options":{"max_rounds":8,"max_derivations":128,"max_evaluations":1024}}}}`
	var output bytes.Buffer
	if err := NewServer().Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
		t.Fatal(err)
	}
	result := response["result"].(map[string]any)
	if result["isError"] != false {
		t.Fatalf("specialization tool failed: %+v", result)
	}
	structured := result["structuredContent"].(map[string]any)
	if structured["hypothesis_value"].(float64) != float64(per.ZyrionIndeterminate) {
		t.Fatalf("specialization promoted the hypothesis: %+v", structured)
	}
	reasoning := structured["reasoning_result"].(map[string]any)
	if reasoning["root_cid"] != "root:mcp-specialization" || reasoning["observed_version"].(float64) != 9 {
		t.Fatalf("specialized execution lost PER scope: %+v", reasoning)
	}
	facts := reasoning["facts"].([]any)
	foundIndeterminate := false
	for _, raw := range facts {
		fact := raw.(map[string]any)
		statement := fact["statement"].(map[string]any)
		if statement["subject"] == "u" && statement["predicate"] == "linked" &&
			statement["object"] == "w" && fact["value"].(float64) == float64(per.ZyrionIndeterminate) {
			foundIndeterminate = true
		}
	}
	if !foundIndeterminate {
		t.Fatalf("unvalidated rule produced no indeterminate derived relation: %+v", facts)
	}
}

func TestMCPDiscoversCrossPredicateComposition(t *testing.T) {
	input := `{"jsonrpc":"2.0","id":51,"method":"tools/call","params":{"name":"arkea.discover_compositions","arguments":{"facts":[{"statement":{"subject":"a","predicate":"owns","object":"b"},"value":1,"evidence_cids":["e1"]},{"statement":{"subject":"b","predicate":"located-in","object":"c"},"value":1,"evidence_cids":["e2"]},{"statement":{"subject":"a","predicate":"eligible-for","object":"c"},"value":1,"evidence_cids":["e3"]},{"statement":{"subject":"d","predicate":"owns","object":"e"},"value":1,"evidence_cids":["e4"]},{"statement":{"subject":"e","predicate":"located-in","object":"f"},"value":1,"evidence_cids":["e5"]},{"statement":{"subject":"d","predicate":"eligible-for","object":"f"},"value":1,"evidence_cids":["e6"]}],"options":{"min_support":2,"max_candidates":16}}}}`
	var output bytes.Buffer
	if err := NewServer().Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
		t.Fatal(err)
	}
	result := response["result"].(map[string]any)
	if result["isError"] != false {
		t.Fatalf("composition discovery failed: %+v", result)
	}
	items := result["structuredContent"].([]any)
	if len(items) != 1 {
		t.Fatalf("unexpected composition hypotheses: %+v", items)
	}
	item := items[0].(map[string]any)
	candidate := item["candidate"].(map[string]any)
	if candidate["id"] != "induced-composition:owns+located-in->eligible-for" ||
		item["status"] != "indeterminate" {
		t.Fatalf("MCP returned an invalid or overclaimed rule: %+v", item)
	}
}

func TestMCPPlansActiveInquiryAndCounterexampleSearch(t *testing.T) {
	hypothesis := arkea.CompositionHypothesis{
		Candidate: arkea.InferenceRule{
			ID: "induced-composition:owns+located-in->eligible-for",
			Premises: []arkea.Pattern{
				{Subject: "$x", Predicate: "owns", Object: "$y"},
				{Subject: "$y", Predicate: "located-in", Object: "$z"},
			},
			Conclusion: arkea.Pattern{Subject: "$x", Predicate: "eligible-for", Object: "$z"},
		},
		Status: "indeterminate", Value: per.ZyrionIndeterminate, Support: 2,
		Examples: []arkea.CompositionExample{
			{
				First:      arkea.ReasoningFact{Statement: arkea.Statement{Subject: "a", Predicate: "owns", Object: "b"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
				Second:     arkea.ReasoningFact{Statement: arkea.Statement{Subject: "b", Predicate: "located-in", Object: "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e2"}},
				Conclusion: arkea.ReasoningFact{Statement: arkea.Statement{Subject: "a", Predicate: "eligible-for", Object: "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e3"}},
			},
			{
				First:      arkea.ReasoningFact{Statement: arkea.Statement{Subject: "d", Predicate: "owns", Object: "e"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e4"}},
				Second:     arkea.ReasoningFact{Statement: arkea.Statement{Subject: "e", Predicate: "located-in", Object: "f"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e5"}},
				Conclusion: arkea.ReasoningFact{Statement: arkea.Statement{Subject: "d", Predicate: "eligible-for", Object: "f"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e6"}},
			},
		},
		EvidenceCIDs: []string{"e1", "e2", "e3", "e4", "e5", "e6"},
	}
	inputValue := map[string]any{
		"hypotheses": []any{hypothesis},
		"facts": []any{
			arkea.ReasoningFact{Statement: arkea.Statement{Subject: "u", Predicate: "owns", Object: "v"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"new:1"}},
			arkea.ReasoningFact{Statement: arkea.Statement{Subject: "v", Predicate: "located-in", Object: "w"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"new:2"}},
			arkea.ReasoningFact{Statement: arkea.Statement{Subject: "x", Predicate: "owns", Object: "y"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"new:3"}},
			arkea.ReasoningFact{Statement: arkea.Statement{Subject: "y", Predicate: "located-in", Object: "z"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"new:4"}},
			arkea.ReasoningFact{Statement: arkea.Statement{Subject: "x", Predicate: "eligible-for", Object: "z"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"new:5"}},
		},
		"max_questions": 8,
	}
	encoded, err := json.Marshal(inputValue)
	if err != nil {
		t.Fatal(err)
	}
	input := `{"jsonrpc":"2.0","id":61,"method":"tools/call","params":{"name":"arkea.plan_active_inquiries","arguments":` + string(encoded) + `}}`
	var output bytes.Buffer
	if err := NewServer().Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
		t.Fatal(err)
	}
	result := response["result"].(map[string]any)
	if result["isError"] != false {
		t.Fatalf("active inquiry tool failed: %+v", result)
	}
	plan := result["structuredContent"].(map[string]any)
	questions := plan["questions"].([]any)
	if len(questions) != 2 {
		t.Fatalf("expected one prediction test and one counterexample search: %+v", plan)
	}
	modes := map[string]bool{}
	for _, raw := range questions {
		question := raw.(map[string]any)
		modes[question["mode"].(string)] = true
	}
	if !modes["test-prediction"] || !modes["seek-counterexample"] {
		t.Fatalf("MCP did not expose both inquiry modes: %+v", modes)
	}
}

func TestMCPReassessesHypothesisFromNewObservations(t *testing.T) {
	facts := []arkea.ReasoningFact{
		{Statement: arkea.Statement{Subject: "a", Predicate: "owns", Object: "b"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e1"}},
		{Statement: arkea.Statement{Subject: "b", Predicate: "located-in", Object: "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e2"}},
		{Statement: arkea.Statement{Subject: "a", Predicate: "eligible-for", Object: "c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e3"}},
		{Statement: arkea.Statement{Subject: "d", Predicate: "owns", Object: "e"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e4"}},
		{Statement: arkea.Statement{Subject: "e", Predicate: "located-in", Object: "f"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e5"}},
		{Statement: arkea.Statement{Subject: "d", Predicate: "eligible-for", Object: "f"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"e6"}},
	}
	hypotheses, err := arkea.DiscoverCompositions(facts, arkea.RuleDiscoveryOptions{MinSupport: 2, MaxCandidates: 16})
	if err != nil || len(hypotheses) != 1 {
		t.Fatalf("fixture discovery failed: hypotheses=%+v err=%v", hypotheses, err)
	}
	args, err := json.Marshal(map[string]any{
		"hypothesis": hypotheses[0],
		"observations": []arkea.ReasoningFact{
			{Statement: arkea.Statement{Subject: "a", Predicate: "eligible-for", Object: "c"}, Value: per.ZyrionFalse, EvidenceCIDs: []string{"counter-evidence"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	input := `{"jsonrpc":"2.0","id":62,"method":"tools/call","params":{"name":"arkea.reassess_hypothesis","arguments":` + string(args) + `}}`
	var output bytes.Buffer
	if err := NewServer().Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
		t.Fatal(err)
	}
	result := response["result"].(map[string]any)
	if result["isError"] != false {
		t.Fatalf("reassessment tool failed: %+v", result)
	}
	report := result["structuredContent"].(map[string]any)
	updated := report["hypothesis"].(map[string]any)
	if updated["status"] != "contradicted" || updated["value"] != float64(per.ZyrionFalse) {
		t.Fatalf("MCP did not preserve explicit counterevidence: %+v", report)
	}
}

type fixedArgumentProposer struct {
	calledWith string
	proposal   ToolArgumentProposal
}

func (p *fixedArgumentProposer) ProposeArguments(questionID string) (ToolArgumentProposal, error) {
	p.calledWith = questionID
	return p.proposal, nil
}

func (p *fixedArgumentProposer) PlanResearch(questionID string) (ToolResearchPlan, error) {
	return ToolResearchPlan{QuestionID: questionID, Decision: "no-match", RequiresReview: true}, nil
}

func TestMCPArgumentProposalRequiresTrustedLocalProposer(t *testing.T) {
	input := `{"jsonrpc":"2.0","id":81,"method":"tools/call","params":{"name":"arkea.propose_mcp_arguments","arguments":{"question_id":"inquiry-1"}}}`
	var output bytes.Buffer
	if err := NewServer().Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
		t.Fatal(err)
	}
	result := response["result"].(map[string]any)
	if result["isError"] != true {
		t.Fatalf("argument proposal must fail closed without trusted wiring: %+v", result)
	}
}

func TestMCPArgumentProposalUsesOnlyCommittedInquiryIdentifier(t *testing.T) {
	proposal := ToolArgumentProposal{
		ID: "proposal-digest", QuestionID: "inquiry-1",
		Decision: "missing-required-arguments", RequiresReview: true,
	}
	proposer := &fixedArgumentProposer{proposal: proposal}
	server := NewServerWithResearchPlanner(proposer)
	input := `{"jsonrpc":"2.0","id":82,"method":"tools/call","params":{"name":"arkea.propose_mcp_arguments","arguments":{"question_id":"inquiry-1"}}}`
	var output bytes.Buffer
	if err := server.Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
		t.Fatal(err)
	}
	result := response["result"].(map[string]any)
	if result["isError"] != false {
		t.Fatalf("argument proposal failed: %+v", result)
	}
	structured := result["structuredContent"].(map[string]any)
	if structured["decision"] != "missing-required-arguments" || structured["requires_review"] != true {
		t.Fatalf("unexpected proposal returned over MCP: %+v", structured)
	}
	if proposer.calledWith != "inquiry-1" {
		t.Fatalf("proposer received unexpected inquiry identifier: %q", proposer.calledWith)
	}
}


type fixedRecursivePlanner struct {
	called   bool
	need     arkea.IntellectualNeed
	options  arkea.GraphRecursiveDecompositionOptions
	plan     arkea.GraphRecursiveDecompositionPlan
}

func (p *fixedRecursivePlanner) PlanRecursiveDecomposition(_ context.Context, need arkea.IntellectualNeed, options arkea.GraphRecursiveDecompositionOptions) (arkea.GraphRecursiveDecompositionPlan, error) {
	p.called = true
	p.need = need
	p.options = options
	return p.plan, nil
}

func TestRecursiveAbstractionPlanningRequiresTrustedLocalPlanner(t *testing.T) {
	input := `{"jsonrpc":"2.0","id":81,"method":"tools/call","params":{"name":"arkea.plan_recursive_abstraction","arguments":{"need":{"id":"need-1","problem":"compose persistent capabilities","required_outcome":"verified composition"},"options":{"max_depth":2,"max_nodes":8,"max_candidates_per_need":4}}}}`
	var output bytes.Buffer
	if err := NewServer().Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
		t.Fatal(err)
	}
	result := response["result"].(map[string]any)
	if result["isError"] != true {
		t.Fatalf("recursive planning should fail closed without trusted local planner: %+v", result)
	}
	message := result["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(message, "trusted local PER recursive decomposition planner is not configured") {
		t.Fatalf("unexpected error: %s", message)
	}
}

func TestRecursiveAbstractionPlanningUsesLocalPERScopeAndReturnsProposalOnly(t *testing.T) {
	need := arkea.IntellectualNeed{ID: "need-2", Problem: "compose persistent capabilities", RequiredOutcome: "verified composition"}
	plan := arkea.GraphRecursiveDecompositionPlan{
		ParentRootCID: "root:local", ParentVersion: 12, EvaluatedNodes: 1,
		Truncated: true, UnresolvedNeedIDs: []string{"need-2/child"},
	}
	planner := &fixedRecursivePlanner{plan: plan}
	server := NewServerWithRecursiveDecompositionPlanner(planner)
	input := `{"jsonrpc":"2.0","id":82,"method":"tools/call","params":{"name":"arkea.plan_recursive_abstraction","arguments":{"need":{"id":"need-2","problem":"compose persistent capabilities","required_outcome":"verified composition"},"options":{"max_depth":2,"max_nodes":8,"max_candidates_per_need":4}}}}`
	var output bytes.Buffer
	if err := server.Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
		t.Fatal(err)
	}
	result := response["result"].(map[string]any)
	if result["isError"] != false || !planner.called {
		t.Fatalf("recursive planner was not called successfully: %+v", result)
	}
	if planner.need.ID != need.ID || planner.options.MaxDepth != 2 || planner.options.MaxNodes != 8 || planner.options.MaxCandidatesPerNeed != 4 {
		t.Fatalf("planner received altered request: need=%+v options=%+v", planner.need, planner.options)
	}
	structured := result["structuredContent"].(map[string]any)
	if structured["parent_root_cid"] != "root:local" || structured["parent_version"] != float64(12) || structured["truncated"] != true {
		t.Fatalf("planner result lost its PER scope or unresolved frontier: %+v", structured)
	}
	if structured["unresolved_need_ids"].([]any)[0] != "need-2/child" {
		t.Fatalf("unresolved need was hidden: %+v", structured)
	}
}

func TestRecursiveAbstractionPlanningRejectsIncompleteNeed(t *testing.T) {
	planner := &fixedRecursivePlanner{}
	server := NewServerWithRecursiveDecompositionPlanner(planner)
	input := `{"jsonrpc":"2.0","id":83,"method":"tools/call","params":{"name":"arkea.plan_recursive_abstraction","arguments":{"need":{"id":"need-3","problem":"   ","required_outcome":"outcome"},"options":{"max_depth":1,"max_nodes":1,"max_candidates_per_need":1}}}}`
	var output bytes.Buffer
	if err := server.Serve(context.Background(), strings.NewReader(input), &output); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(output.Bytes()), &response); err != nil {
		t.Fatal(err)
	}
	result := response["result"].(map[string]any)
	if result["isError"] != true || planner.called {
		t.Fatalf("incomplete need reached planner: %+v", result)
	}
}
