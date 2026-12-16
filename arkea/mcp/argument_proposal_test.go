package mcp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/yecharlot/PrismaTec-PER/arkea"
)

func registerProposalTestClient(t *testing.T, schema string) (*Client, *fakeTransport) {
	t.Helper()
	transport := &fakeTransport{responses: map[string]json.RawMessage{
		"initialize": json.RawMessage(`{"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":"inventory","version":"1.0"}}`),
		"tools/list": json.RawMessage(`{"tools":[{"name":"lookup_device_location","description":"Find device location in warehouse inventory","inputSchema":` + schema + `}]}`),
	}}
	client := NewClient()
	_, err := client.RegisterServer(context.Background(), "inventory", transport, []ToolGrant{{
		ServerID: "inventory", ToolName: "lookup_device_location",
	}})
	if err != nil {
		t.Fatal(err)
	}
	return client, transport
}

func proposalForTest(t *testing.T, client *Client, question arkea.InquiryQuestion) ToolArgumentProposal {
	t.Helper()
	plan := client.PlanResearch(question)
	if plan.Decision != "candidate-selected" {
		t.Fatalf("expected selected research plan, got %#v", plan)
	}
	proposal, err := client.buildToolArgumentProposal(question, "inquiry-plan-cid", "opened-event-cid", plan)
	if err != nil {
		t.Fatal(err)
	}
	return proposal
}

func TestBuildToolArgumentProposalCopiesOnlyCanonicalInquiryFields(t *testing.T) {
	schema := `{"type":"object","properties":{"target_subject":{"type":"string"},"target_predicate":{"type":"string"},"target_object":{"type":"string"},"device_id":{"type":"string"}},"required":["target_subject","target_predicate","target_object"],"additionalProperties":false}`
	client, transport := registerProposalTestClient(t, schema)
	defer client.Close()

	proposal := proposalForTest(t, client, researchTestQuestion())
	if proposal.Decision != "invocation-ready" || !proposal.RequiresReview {
		t.Fatalf("unexpected proposal decision: %#v", proposal)
	}
	var arguments map[string]string
	if err := json.Unmarshal(proposal.Arguments, &arguments); err != nil {
		t.Fatal(err)
	}
	if len(arguments) != 3 || arguments["target_subject"] != "device" ||
		arguments["target_predicate"] != "located-in" || arguments["target_object"] != "warehouse" {
		t.Fatalf("unexpected canonical argument mapping: %#v", arguments)
	}
	if _, guessed := arguments["device_id"]; guessed {
		t.Fatal("proposal invented a device identifier from the subject")
	}
	if err := ValidateToolArgumentProposal(proposal); err != nil {
		t.Fatalf("valid proposal failed integrity validation: %v", err)
	}
	for _, field := range proposal.Fields {
		if field.Name == "device_id" && field.Status != ArgumentMappingMissing {
			t.Fatalf("unmapped optional field should remain missing: %#v", field)
		}
	}
	transport.mu.Lock()
	defer transport.mu.Unlock()
	for _, method := range transport.requests {
		if method == "tools/call" {
			t.Fatal("proposal creation must not invoke a remote tool")
		}
	}
}

func TestBuildToolArgumentProposalBlocksMissingRequiredArguments(t *testing.T) {
	schema := `{"type":"object","properties":{"target_subject":{"type":"string"},"device_id":{"type":"string"}},"required":["target_subject","device_id"],"additionalProperties":false}`
	client, _ := registerProposalTestClient(t, schema)
	defer client.Close()

	proposal := proposalForTest(t, client, researchTestQuestion())
	if proposal.Decision != "missing-required-arguments" {
		t.Fatalf("missing required device_id must block readiness: %#v", proposal)
	}
	if err := ValidateToolArgumentProposal(proposal); err != nil {
		t.Fatalf("blocked proposal should still pass integrity validation: %v", err)
	}
	var arguments map[string]json.RawMessage
	if err := json.Unmarshal(proposal.Arguments, &arguments); err != nil {
		t.Fatal(err)
	}
	if _, exists := arguments["device_id"]; exists {
		t.Fatal("missing device identifier was fabricated")
	}
}

func TestBuildToolArgumentProposalRejectsTypeAndEnumMismatch(t *testing.T) {
	cases := []struct {
		name   string
		schema string
	}{
		{name: "type", schema: `{"type":"object","properties":{"target_subject":{"type":"integer"}},"required":["target_subject"]}`},
		{name: "enum", schema: `{"type":"object","properties":{"target_subject":{"type":"string","enum":["sensor-a","sensor-b"]}},"required":["target_subject"]}`},
		{name: "string-length", schema: `{"type":"object","properties":{"target_subject":{"type":"string","maxLength":2}},"required":["target_subject"]}`},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			client, _ := registerProposalTestClient(t, test.schema)
			defer client.Close()
			proposal := proposalForTest(t, client, researchTestQuestion())
			if proposal.Decision != "type-incompatible" {
				t.Fatalf("incompatible source must block readiness: %#v", proposal)
			}
			if err := ValidateToolArgumentProposal(proposal); err != nil {
				t.Fatalf("blocked proposal should pass integrity validation: %v", err)
			}
		})
	}
}

func TestBuildToolArgumentProposalRejectsStalePlanAndTampering(t *testing.T) {
	schema := `{"type":"object","properties":{"target_subject":{"type":"string"}},"required":["target_subject"]}`
	client, _ := registerProposalTestClient(t, schema)
	defer client.Close()
	question := researchTestQuestion()
	plan := client.PlanResearch(question)
	plan.ID = "stale"
	if _, err := client.buildToolArgumentProposal(question, "inquiry-plan-cid", "opened-event-cid", plan); err == nil {
		t.Fatal("stale or modified plan was accepted")
	}

	proposal := proposalForTest(t, client, question)
	proposal.Arguments = json.RawMessage(`{"target_subject":"forged"}`)
	if err := ValidateToolArgumentProposal(proposal); err == nil {
		t.Fatal("tampered argument bytes were accepted")
	}
}

func TestPERInquiryResearchPlannerProposesFromCommittedInquiryOnly(t *testing.T) {
	schema := `{"type":"object","properties":{"target_subject":{"type":"string"}},"required":["target_subject"],"additionalProperties":false}`
	client, transport := registerProposalTestClient(t, schema)
	defer client.Close()
	question := researchTestQuestion()
	reader := staticInquiryReader{records: []arkea.ActiveInquiryRecord{{
		Question: question, PlanID: "committed-inquiry-plan", OpenedEventCID: "committed-opening-event", Status: arkea.ActiveInquiryPending,
	}}}
	planner, err := NewPERInquiryResearchPlanner(context.Background(), reader, client)
	if err != nil {
		t.Fatal(err)
	}
	proposal, err := planner.ProposeArguments(question.ID)
	if err != nil {
		t.Fatal(err)
	}
	if proposal.InquiryPlanID != "committed-inquiry-plan" || proposal.InquiryEventCID != "committed-opening-event" ||
		proposal.Decision != "invocation-ready" {
		t.Fatalf("proposal was not bound to committed inquiry record: %#v", proposal)
	}
	transport.mu.Lock()
	defer transport.mu.Unlock()
	for _, method := range transport.requests {
		if method == "tools/call" {
			t.Fatal("PER-backed proposal path must not execute a tool")
		}
	}
}

func TestPERInquiryResearchPlannerRejectsUncommittedProposalSources(t *testing.T) {
	client, _ := registerProposalTestClient(t, `{"type":"object","properties":{"target_subject":{"type":"string"}},"required":["target_subject"]}`)
	defer client.Close()
	question := researchTestQuestion()
	reader := staticInquiryReader{records: []arkea.ActiveInquiryRecord{{
		Question: question, Status: arkea.ActiveInquiryPending,
	}}}
	planner, err := NewPERInquiryResearchPlanner(context.Background(), reader, client)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := planner.ProposeArguments(question.ID); err == nil {
		t.Fatal("proposal without committed plan/event references was accepted")
	}
}
