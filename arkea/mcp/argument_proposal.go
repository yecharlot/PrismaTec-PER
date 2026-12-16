package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/yecharlot/PrismaTec-PER/arkea"
)

const argumentMappingRuleID = "arkea.inquiry-field"
const argumentMappingRuleVersion = 1

type ArgumentSourceKind string

const (
	ArgumentSourceInquiryIdentity ArgumentSourceKind = "inquiry-identity"
	ArgumentSourceInquiryTarget   ArgumentSourceKind = "inquiry-target"
	ArgumentSourceInquiryContext  ArgumentSourceKind = "inquiry-context"
)

type ArgumentMappingStatus string

const (
	ArgumentMappingExact            ArgumentMappingStatus = "exact"
	ArgumentMappingAmbiguous        ArgumentMappingStatus = "ambiguous"
	ArgumentMappingMissing          ArgumentMappingStatus = "missing"
	ArgumentMappingTypeIncompatible ArgumentMappingStatus = "type-incompatible"
	ArgumentMappingUnsupported      ArgumentMappingStatus = "unsupported"
)

// ProposedToolArgument records both the value and the exact inquiry field from
// which it was copied. Unresolved optional properties remain visible here.
type ProposedToolArgument struct {
	Name               string                `json:"name"`
	DeclaredType       string                `json:"declared_type"`
	Value              json.RawMessage       `json:"value,omitempty"`
	SourceKind         ArgumentSourceKind    `json:"source_kind,omitempty"`
	SourcePath         string                `json:"source_path,omitempty"`
	SourceValue        string                `json:"source_value,omitempty"`
	MappingRuleID      string                `json:"mapping_rule_id,omitempty"`
	MappingRuleVersion int                   `json:"mapping_rule_version,omitempty"`
	Status             ArgumentMappingStatus `json:"status"`
}

// ToolGrantSnapshot binds the proposal to the exact locally granted server/tool
// pair. It is not a remote server identity assertion.
type ToolGrantSnapshot struct {
	ServerID string `json:"server_id"`
	ToolName string `json:"tool_name"`
	Digest   string `json:"digest"`
}

// ToolArgumentProposal is a digest-bound in-memory proposal. It is not persisted,
// reviewed, approved, or executable by itself.
type ToolArgumentProposal struct {
	ID              string                 `json:"id"`
	QuestionID      string                 `json:"question_id"`
	InquiryPlanID   string                 `json:"inquiry_plan_id"`
	InquiryEventCID string                 `json:"inquiry_event_cid"`
	ResearchPlanID  string                 `json:"research_plan_id"`
	ServerID        string                 `json:"server_id"`
	ServerName      string                 `json:"server_name"`
	ServerVersion   string                 `json:"server_version"`
	ToolName        string                 `json:"tool_name"`
	InputSchema     json.RawMessage        `json:"input_schema"`
	SchemaDigest    string                 `json:"schema_digest"`
	Arguments       json.RawMessage        `json:"arguments"`
	ArgumentsDigest string                 `json:"arguments_digest"`
	Grant           ToolGrantSnapshot      `json:"grant"`
	Fields          []ProposedToolArgument `json:"fields"`
	Decision        string                 `json:"decision"`
	Reason          string                 `json:"reason"`
	RequiresReview  bool                   `json:"requires_review"`
}

type inquiryArgumentSource struct {
	kind  ArgumentSourceKind
	path  string
	value string
}

// BuildToolArgumentProposal derives only exact, canonical inquiry-field copies.
// It does not use tool descriptions, model output, lexical similarity, defaults,
// or domain-specific transformations as argument sources.
func (c *Client) buildToolArgumentProposal(
	question arkea.InquiryQuestion,
	inquiryPlanID, inquiryEventCID string,
	plan ToolResearchPlan,
) (ToolArgumentProposal, error) {
	if c == nil || strings.TrimSpace(question.ID) == "" ||
		strings.TrimSpace(inquiryPlanID) == "" || strings.TrimSpace(inquiryEventCID) == "" {
		return ToolArgumentProposal{}, fmt.Errorf("arkea MCP: committed inquiry identity, plan ID, event CID, and client are required")
	}
	if plan.Decision != "candidate-selected" || plan.Selected == nil ||
		plan.QuestionID != question.ID || plan.Target != question.Target ||
		plan.ID == "" || plan.ID != researchPlanDigest(plan) {
		return ToolArgumentProposal{}, fmt.Errorf("arkea MCP: research plan is invalid, stale, or has no unique selected capability")
	}

	current := c.PlanResearch(question)
	if current.ID != plan.ID {
		return ToolArgumentProposal{}, fmt.Errorf("arkea MCP: research plan is stale relative to current capabilities or grants")
	}

	serverID, toolName := plan.Selected.ServerID, plan.Selected.ToolName
	c.mu.RLock()
	server := c.servers[serverID]
	_, granted := c.grants[serverID][toolName]
	if server == nil || !granted || c.closed {
		c.mu.RUnlock()
		return ToolArgumentProposal{}, fmt.Errorf("arkea MCP: selected capability is no longer locally granted")
	}
	descriptor := cloneServerDescriptor(server.descriptor)
	c.mu.RUnlock()
	tool, ok := findTool(descriptor.Tools, toolName)
	if !ok {
		return ToolArgumentProposal{}, fmt.Errorf("arkea MCP: selected tool is no longer discovered")
	}

	schemaValue, err := decodeStrictJSON(tool.InputSchema)
	if err != nil {
		return ToolArgumentProposal{}, fmt.Errorf("arkea MCP: selected tool schema is invalid: %w", err)
	}
	schema, ok := schemaValue.(map[string]any)
	if !ok || schema["type"] != "object" {
		return ToolArgumentProposal{}, fmt.Errorf("arkea MCP: selected tool schema must be an object")
	}
	if err := validateSchemaDefinition(schema, 0); err != nil {
		return ToolArgumentProposal{}, fmt.Errorf("arkea MCP: selected tool schema is unsupported: %w", err)
	}
	properties, _ := schema["properties"].(map[string]any)
	requiredSet := make(map[string]struct{})
	if rawRequired, exists := schema["required"]; exists {
		required, valid := rawRequired.([]any)
		if !valid {
			return ToolArgumentProposal{}, fmt.Errorf("arkea MCP: required schema field is malformed")
		}
		for _, rawName := range required {
			name, valid := rawName.(string)
			if !valid {
				return ToolArgumentProposal{}, fmt.Errorf("arkea MCP: required schema entry is not a string")
			}
			requiredSet[name] = struct{}{}
		}
	}

	names := make([]string, 0, len(properties))
	for name := range properties {
		names = append(names, name)
	}
	sort.Strings(names)
	argumentObject := make(map[string]json.RawMessage)
	fields := make([]ProposedToolArgument, 0, len(names))
	missingRequired, incompatible := false, false
	for _, name := range names {
		property, ok := properties[name].(map[string]any)
		if !ok {
			return ToolArgumentProposal{}, fmt.Errorf("arkea MCP: property %q has an invalid schema", name)
		}
		typeName, _ := property["type"].(string)
		field := ProposedToolArgument{Name: name, DeclaredType: typeName, Status: ArgumentMappingMissing}
		source, mapped := canonicalInquiryArgument(name, question)
		if mapped {
			field.SourceKind, field.SourcePath, field.SourceValue = source.kind, source.path, source.value
			field.MappingRuleID, field.MappingRuleVersion = argumentMappingRuleID, argumentMappingRuleVersion
			if typeName != "string" {
				field.Status = ArgumentMappingTypeIncompatible
				incompatible = true
			} else {
				value, marshalErr := json.Marshal(source.value)
				if marshalErr != nil {
					return ToolArgumentProposal{}, marshalErr
				}
				decoded, decodeErr := decodeStrictJSON(value)
				if decodeErr != nil {
					return ToolArgumentProposal{}, decodeErr
				}
				if validateErr := validateSchemaValue(property, decoded, "$."+name, 0); validateErr != nil {
					field.Status = ArgumentMappingTypeIncompatible
					incompatible = true
				} else {
					field.Value = append(json.RawMessage(nil), value...)
					field.Status = ArgumentMappingExact
					argumentObject[name] = append(json.RawMessage(nil), value...)
				}
			}
		}
		if _, required := requiredSet[name]; required && field.Status != ArgumentMappingExact {
			missingRequired = true
		}
		fields = append(fields, field)
	}

	arguments, err := json.Marshal(argumentObject)
	if err != nil {
		return ToolArgumentProposal{}, err
	}
	if len(arguments) > maxToolArgumentsBytes {
		return ToolArgumentProposal{}, fmt.Errorf("arkea MCP: proposed arguments exceed %d bytes", maxToolArgumentsBytes)
	}
	decision, reason := "invocation-ready", "Every required argument was copied from an exact, typed inquiry field; explicit review is still required."
	switch {
	case incompatible:
		decision, reason = "type-incompatible", "At least one exact inquiry-field mapping violates the declared argument type or constraints."
	case missingRequired:
		decision, reason = "missing-required-arguments", "One or more required properties have no exact, typed source in the committed inquiry."
	default:
		if err := validateToolArguments(tool.InputSchema, arguments); err != nil {
			return ToolArgumentProposal{}, fmt.Errorf("arkea MCP: completed proposal failed schema validation: %w", err)
		}
	}

	schemaSum := sha256.Sum256(tool.InputSchema)
	argumentSum := sha256.Sum256(arguments)
	grantBytes, _ := json.Marshal(struct {
		ServerID string `json:"server_id"`
		ToolName string `json:"tool_name"`
	}{serverID, toolName})
	grantSum := sha256.Sum256(grantBytes)
	proposal := ToolArgumentProposal{
		QuestionID: question.ID, InquiryPlanID: inquiryPlanID, InquiryEventCID: inquiryEventCID,
		ResearchPlanID: plan.ID, ServerID: serverID, ServerName: descriptor.Name,
		ServerVersion: descriptor.Version, ToolName: toolName,
		InputSchema:     append(json.RawMessage(nil), tool.InputSchema...),
		SchemaDigest:    hex.EncodeToString(schemaSum[:]),
		Arguments:       append(json.RawMessage(nil), arguments...),
		ArgumentsDigest: hex.EncodeToString(argumentSum[:]),
		Grant:           ToolGrantSnapshot{ServerID: serverID, ToolName: toolName, Digest: hex.EncodeToString(grantSum[:])},
		Fields:          fields, Decision: decision, Reason: reason, RequiresReview: true,
	}
	proposal.ID = toolArgumentProposalDigest(proposal)
	return proposal, nil
}

func canonicalInquiryArgument(name string, question arkea.InquiryQuestion) (inquiryArgumentSource, bool) {
	var source inquiryArgumentSource
	switch name {
	case "inquiry_id":
		source = inquiryArgumentSource{ArgumentSourceInquiryIdentity, "question.id", question.ID}
	case "target_subject":
		source = inquiryArgumentSource{ArgumentSourceInquiryTarget, "question.target.subject", question.Target.Subject}
	case "target_predicate":
		source = inquiryArgumentSource{ArgumentSourceInquiryTarget, "question.target.predicate", question.Target.Predicate}
	case "target_object":
		source = inquiryArgumentSource{ArgumentSourceInquiryTarget, "question.target.object", question.Target.Object}
	case "inquiry_rationale":
		source = inquiryArgumentSource{ArgumentSourceInquiryContext, "question.rationale", question.Rationale}
	case "inquiry_mode":
		source = inquiryArgumentSource{ArgumentSourceInquiryContext, "question.mode", string(question.Mode)}
	default:
		return inquiryArgumentSource{}, false
	}
	if strings.TrimSpace(source.value) == "" || !utf8.ValidString(source.value) {
		return inquiryArgumentSource{}, false
	}
	return source, true
}

func toolArgumentProposalDigest(proposal ToolArgumentProposal) string {
	proposal.ID = ""
	encoded, _ := json.Marshal(proposal)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// ValidateToolArgumentProposal checks internal digests and schema validity. It
// does not check live grants, persist the proposal, or approve execution.
func ValidateToolArgumentProposal(proposal ToolArgumentProposal) error {
	if proposal.ID == "" || proposal.ID != toolArgumentProposalDigest(proposal) {
		return fmt.Errorf("arkea MCP: proposal digest is invalid")
	}
	if proposal.QuestionID == "" || proposal.InquiryPlanID == "" || proposal.InquiryEventCID == "" ||
		proposal.ResearchPlanID == "" || proposal.ServerID == "" || proposal.ToolName == "" ||
		proposal.SchemaDigest == "" || proposal.ArgumentsDigest == "" || !proposal.RequiresReview ||
		proposal.Grant.ServerID != proposal.ServerID || proposal.Grant.ToolName != proposal.ToolName {
		return fmt.Errorf("arkea MCP: proposal identity, grant binding, or review requirement is incomplete")
	}
	if proposal.Decision != "invocation-ready" && proposal.Decision != "missing-required-arguments" &&
		proposal.Decision != "type-incompatible" && proposal.Decision != "schema-unsupported" &&
		proposal.Decision != "ambiguous-arguments" && proposal.Decision != "permission-required" &&
		proposal.Decision != "plan-stale" {
		return fmt.Errorf("arkea MCP: proposal decision is unsupported")
	}
	grantBytes, _ := json.Marshal(struct {
		ServerID string `json:"server_id"`
		ToolName string `json:"tool_name"`
	}{proposal.ServerID, proposal.ToolName})
	grantSum := sha256.Sum256(grantBytes)
	if hex.EncodeToString(grantSum[:]) != proposal.Grant.Digest {
		return fmt.Errorf("arkea MCP: grant snapshot digest mismatch")
	}
	schemaSum := sha256.Sum256(proposal.InputSchema)
	argumentSum := sha256.Sum256(proposal.Arguments)
	if hex.EncodeToString(schemaSum[:]) != proposal.SchemaDigest ||
		hex.EncodeToString(argumentSum[:]) != proposal.ArgumentsDigest {
		return fmt.Errorf("arkea MCP: schema or argument digest mismatch")
	}
	decodedArguments, err := decodeStrictJSON(proposal.Arguments)
	if err != nil {
		return fmt.Errorf("arkea MCP: proposal arguments are malformed: %w", err)
	}
	if _, ok := decodedArguments.(map[string]any); !ok {
		return fmt.Errorf("arkea MCP: proposal arguments must be a JSON object")
	}
	if proposal.Decision == "invocation-ready" {
		if err := validateToolArguments(proposal.InputSchema, proposal.Arguments); err != nil {
			return fmt.Errorf("arkea MCP: proposal arguments fail schema validation: %w", err)
		}
	}
	return nil
}

// ProposeArguments resolves the inquiry from committed PER memory, then creates
// a proposal without invoking the selected remote tool.
func (p *PERInquiryResearchPlanner) ProposeArguments(questionID string) (ToolArgumentProposal, error) {
	if p == nil || p.ctx == nil || p.inquiries == nil || p.client == nil || strings.TrimSpace(questionID) == "" {
		return ToolArgumentProposal{}, fmt.Errorf("arkea MCP: invalid argument proposal request")
	}
	records, err := p.inquiries.Records(p.ctx)
	if err != nil {
		return ToolArgumentProposal{}, fmt.Errorf("arkea MCP: read committed inquiries: %w", err)
	}
	for _, record := range records {
		if record.Question.ID != questionID {
			continue
		}
		if record.Status != arkea.ActiveInquiryPending {
			return ToolArgumentProposal{}, fmt.Errorf("arkea MCP: inquiry %q is not pending", questionID)
		}
		if strings.TrimSpace(record.PlanID) == "" || strings.TrimSpace(record.OpenedEventCID) == "" {
			return ToolArgumentProposal{}, fmt.Errorf("arkea MCP: committed inquiry lacks its plan or opening event reference")
		}
		plan := p.client.PlanResearch(record.Question)
		return p.client.BuildToolArgumentProposal(record.Question, record.PlanID, record.OpenedEventCID, plan)
	}
	return ToolArgumentProposal{}, fmt.Errorf("arkea MCP: committed inquiry %q not found", questionID)
}

