package mcp

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/yecharlot/PrismaTec-PER/arkea"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const maxToolInterpretationBytes = 64 * 1024

// ToolInterpretation is a semantic reading of text returned by an MCP tool.
// Assertions remain Zyrion-Indeterminate: interpretation is not verification.
type ToolInterpretation struct {
	InvocationID string                    `json:"invocation_id"`
	ServerID     string                    `json:"server_id"`
	ServerName   string                    `json:"server_name"`
	ToolName     string                    `json:"tool_name"`
	Assertions   []arkea.SemanticAssertion `json:"assertions"`
	Unresolved   []string                  `json:"unresolved,omitempty"`
	Complete     bool                      `json:"complete"`
}

// InterpretToolObservation sends only text content blocks through ARKEA's
// bounded native language interpreter. Structured payloads and non-text blocks
// are not guessed into assertions. No source authenticity or truth is implied.
func InterpretToolObservation(observation ToolObservation, language string) (ToolInterpretation, error) {
	if strings.TrimSpace(observation.InvocationID) == "" ||
		strings.TrimSpace(observation.ServerID) == "" ||
		strings.TrimSpace(observation.ServerName) == "" ||
		strings.TrimSpace(observation.ToolName) == "" {
		return ToolInterpretation{}, fmt.Errorf("arkea MCP: tool observation provenance is incomplete")
	}
	if observation.IsError {
		return ToolInterpretation{}, fmt.Errorf("arkea MCP: tool returned an error and cannot be interpreted as evidence")
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(observation.Content, &blocks); err != nil || blocks == nil {
		return ToolInterpretation{}, fmt.Errorf("arkea MCP: tool content is not a valid content-block array")
	}
	result := ToolInterpretation{
		InvocationID: observation.InvocationID,
		ServerID:     observation.ServerID,
		ServerName:   observation.ServerName,
		ToolName:     observation.ToolName,
		Complete:     true,
	}
	totalBytes := 0
	textBlocks := 0
	for _, block := range blocks {
		if block.Type != "text" {
			continue
		}
		text := strings.TrimSpace(block.Text)
		if text == "" {
			continue
		}
		totalBytes += len(text)
		if totalBytes > maxToolInterpretationBytes {
			return ToolInterpretation{}, fmt.Errorf("arkea MCP: tool text exceeds interpretation limit")
		}
		textBlocks++
		interpreted, err := arkea.InterpretLanguage(text, language, nil)
		if err != nil {
			return ToolInterpretation{}, err
		}
		result.Assertions = append(result.Assertions, interpreted.Assertions...)
		result.Unresolved = append(result.Unresolved, interpreted.Unresolved...)
		if !interpreted.Complete {
			result.Complete = false
		}
	}
	if textBlocks == 0 {
		return ToolInterpretation{}, fmt.Errorf("arkea MCP: tool result contains no interpretable text blocks")
	}
	if len(result.Assertions) == 0 {
		result.Complete = false
	}
	return result, nil
}

// Facts returns detached, indeterminate reasoning facts. Provenance remains
// attached to ToolInterpretation and must be retained by the caller separately.
func (i ToolInterpretation) Facts() ([]arkea.ReasoningFact, error) {
	facts := make([]arkea.ReasoningFact, 0, len(i.Assertions))
	for _, assertion := range i.Assertions {
		if assertion.Polarity != "positive" || assertion.Quantifier != "unspecified" || assertion.Modality != "asserted" {
			return nil, fmt.Errorf("arkea MCP: assertion polarity, quantifier, or modality cannot be safely flattened into a reasoning fact")
		}
		facts = append(facts, arkea.ReasoningFact{
			Statement: arkea.Statement{
				Subject: assertion.Subject, Predicate: assertion.Predicate, Object: assertion.Object,
			},
			Value: per.ZyrionIndeterminate,
		})
	}
	return facts, nil
}
