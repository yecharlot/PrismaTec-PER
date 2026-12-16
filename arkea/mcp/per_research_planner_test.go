package mcp

import (
	"context"
	"errors"
	"encoding/json"
	"testing"

	"github.com/yecharlot/PrismaTec-PER/arkea"
)

type staticInquiryReader struct {
	records []arkea.ActiveInquiryRecord
	err     error
}

func (r staticInquiryReader) Records(context.Context) ([]arkea.ActiveInquiryRecord, error) {
	return r.records, r.err
}

func TestPERInquiryResearchPlannerUsesCommittedPendingRecord(t *testing.T) {
	question := researchTestQuestion()
	reader := staticInquiryReader{records: []arkea.ActiveInquiryRecord{{
		Question: question, Status: arkea.ActiveInquiryPending,
	}}}
	client := NewClient()
	_, err := client.RegisterServer(context.Background(), "inventory", &fakeTransport{responses: map[string]json.RawMessage{
		"initialize": json.RawMessage(`{"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":"inventory","version":"1"}}`),
		"tools/list": json.RawMessage(`{"tools":[{"name":"lookup_device_warehouse","description":"Find device location in warehouse inventory","inputSchema":{"type":"object","properties":{"query":{"type":"string"}},"required":["query"],"additionalProperties":false}}]}`),
	}}, []ToolGrant{{ServerID: "inventory", ToolName: "lookup_device_warehouse"}})
	if err != nil {
		t.Fatal(err)
	}
	planner, err := NewPERInquiryResearchPlanner(context.Background(), reader, client)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := planner.PlanResearch(question.ID)
	if err != nil {
		t.Fatal(err)
	}
	if plan.QuestionID != question.ID || plan.Target != question.Target ||
		plan.Decision != "candidate-selected" || plan.Selected == nil ||
		plan.Selected.ToolName != "lookup_device_warehouse" || !plan.Selected.Granted {
		t.Fatalf("planner did not resolve committed inquiry and local MCP grant correctly: %#v", plan)
	}
}

func TestPERInquiryResearchPlannerRejectsMissingTerminalAndUnreadableRecords(t *testing.T) {
	question := researchTestQuestion()
	cases := []struct {
		name   string
		reader staticInquiryReader
	}{
		{name: "missing"},
		{name: "terminal", reader: staticInquiryReader{records: []arkea.ActiveInquiryRecord{{
			Question: question, Status: arkea.ActiveInquiryClosed,
		}}}},
		{name: "unreadable", reader: staticInquiryReader{err: errors.New("storage unavailable")}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			planner, err := NewPERInquiryResearchPlanner(context.Background(), test.reader, NewClient())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := planner.PlanResearch(question.ID); err == nil {
				t.Fatal("expected planning to fail closed")
			}
		})
	}
}

func TestNewPERInquiryResearchPlannerRequiresTrustedDependencies(t *testing.T) {
	if _, err := NewPERInquiryResearchPlanner(context.Background(), nil, NewClient()); err == nil {
		t.Fatal("nil inquiry reader was accepted")
	}
	if _, err := NewPERInquiryResearchPlanner(context.Background(), staticInquiryReader{}, nil); err == nil {
		t.Fatal("nil MCP client was accepted")
	}
}
