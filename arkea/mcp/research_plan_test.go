package mcp

import (
	"encoding/json"
	"testing"

	"github.com/yecharlot/PrismaTec-PER/arkea"
)

func researchTestQuestion() arkea.InquiryQuestion {
	return arkea.InquiryQuestion{
		ID: "inquiry-1",
		Target: arkea.Statement{
			Subject: "device", Predicate: "located-in", Object: "warehouse",
		},
		Rationale: "Find an independent location observation for this device",
	}
}

func researchTestServers() []ServerDescriptor {
	return []ServerDescriptor{
		{
			ServerID: "inventory", Name: "Inventory MCP",
			Tools: []ToolDescriptor{
				{
					Name:        "search_device_location",
					Description: "Search inventory records for a device location and warehouse",
					InputSchema: json.RawMessage(`{"type":"object","properties":{"device_id":{"type":"string"},"warehouse":{"type":"string"}},"required":["device_id"],"additionalProperties":false}`),
				},
				{
					Name:        "list_suppliers",
					Description: "List supplier catalog entries",
					InputSchema: json.RawMessage(`{"type":"object","properties":{"limit":{"type":"integer"}},"required":[],"additionalProperties":false}`),
				},
			},
		},
	}
}

func TestBuildToolResearchPlanSelectsUniqueGrantedCapability(t *testing.T) {
	plan := BuildToolResearchPlan(researchTestQuestion(), researchTestServers(), map[string]map[string]struct{}{
		"inventory": {"search_device_location": {}},
	})
	if plan.Decision != "candidate-selected" || plan.Selected == nil {
		t.Fatalf("expected a selected candidate, got decision=%q reason=%q", plan.Decision, plan.Reason)
	}
	if plan.Selected.ToolName != "search_device_location" || !plan.Selected.Granted {
		t.Fatalf("unexpected selected capability: %#v", plan.Selected)
	}
	if len(plan.Selected.RequiredArgs) != 1 || plan.Selected.RequiredArgs[0] != "device_id" {
		t.Fatalf("required arguments not preserved: %#v", plan.Selected.RequiredArgs)
	}
	if !plan.RequiresReview || plan.ID == "" {
		t.Fatalf("plan must be identified and require review: %#v", plan)
	}
}

func TestBuildToolResearchPlanDoesNotSelectWithoutGrant(t *testing.T) {
	plan := BuildToolResearchPlan(researchTestQuestion(), researchTestServers(), nil)
	if plan.Decision != "permission-required" || plan.Selected != nil {
		t.Fatalf("ungranted tool was selected: %#v", plan)
	}
}

func TestBuildToolResearchPlanReportsTiedGrantedCapabilities(t *testing.T) {
	servers := researchTestServers()
	servers[0].Tools = append(servers[0].Tools, ToolDescriptor{
		Name:        "search_device_location_alt",
		Description: "Search inventory records for a device location and warehouse",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"device_id":{"type":"string"},"warehouse":{"type":"string"}},"required":["device_id"],"additionalProperties":false}`),
	})
	plan := BuildToolResearchPlan(researchTestQuestion(), servers, map[string]map[string]struct{}{
		"inventory": {"search_device_location": {}, "search_device_location_alt": {}},
	})
	if plan.Decision != "ambiguous" || plan.Selected != nil {
		t.Fatalf("tied capabilities must remain ambiguous: %#v", plan)
	}
}

func TestBuildToolResearchPlanIsDeterministicAndRejectsEmptyInquiry(t *testing.T) {
	question := researchTestQuestion()
	grants := map[string]map[string]struct{}{"inventory": {"search_device_location": {}}}
	first := BuildToolResearchPlan(question, researchTestServers(), grants)
	second := BuildToolResearchPlan(question, researchTestServers(), grants)
	if first.ID != second.ID {
		t.Fatalf("plan digest changed for identical inputs: %q != %q", first.ID, second.ID)
	}
	empty := BuildToolResearchPlan(arkea.InquiryQuestion{}, researchTestServers(), grants)
	if empty.Decision != "invalid-inquiry" || empty.Selected != nil {
		t.Fatalf("invalid inquiry should fail closed: %#v", empty)
	}
}
