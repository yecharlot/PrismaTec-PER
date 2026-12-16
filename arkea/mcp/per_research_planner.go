package mcp

import (
	"context"
	"fmt"

	"github.com/yecharlot/PrismaTec-PER/arkea"
)

// ActiveInquiryReader is implemented by PERActiveInquiryMemory. Records must
// represent the committed, recoverable inquiry projection.
type ActiveInquiryReader interface {
	Records(context.Context) ([]arkea.ActiveInquiryRecord, error)
}

// PERInquiryResearchPlanner resolves only pending inquiries from committed
// PER memory and matches them against this process's MCP registry and grants.
type PERInquiryResearchPlanner struct {
	ctx       context.Context
	inquiries ActiveInquiryReader
	client    *Client
}

func NewPERInquiryResearchPlanner(
	ctx context.Context,
	inquiries ActiveInquiryReader,
	client *Client,
) (*PERInquiryResearchPlanner, error) {
	if ctx == nil || inquiries == nil || client == nil {
		return nil, fmt.Errorf("arkea MCP: PER inquiry planner requires context, committed inquiry reader, and MCP client")
	}
	return &PERInquiryResearchPlanner{ctx: ctx, inquiries: inquiries, client: client}, nil
}

// PlanResearch never accepts inquiry content, tool descriptors, or grants from
// the MCP caller. All three are resolved from trusted local state.
func (p *PERInquiryResearchPlanner) PlanResearch(questionID string) (ToolResearchPlan, error) {
	if p == nil || p.ctx == nil || p.inquiries == nil || p.client == nil || questionID == "" {
		return ToolResearchPlan{}, fmt.Errorf("arkea MCP: invalid PER research planning request")
	}
	records, err := p.inquiries.Records(p.ctx)
	if err != nil {
		return ToolResearchPlan{}, fmt.Errorf("arkea MCP: read committed inquiries: %w", err)
	}
	for _, record := range records {
		if record.Question.ID != questionID {
			continue
		}
		if record.Status != arkea.ActiveInquiryPending {
			return ToolResearchPlan{}, fmt.Errorf("arkea MCP: inquiry %q is not pending", questionID)
		}
		return p.client.PlanResearch(record.Question), nil
	}
	return ToolResearchPlan{}, fmt.Errorf("arkea MCP: committed inquiry %q not found", questionID)
}
