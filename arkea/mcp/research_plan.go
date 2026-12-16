package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"unicode"

	"github.com/yecharlot/PrismaTec-PER/arkea"
)

// ResearchCandidate is a deterministic match between an active inquiry and a
// discovered MCP tool. Tool metadata is untrusted and a match is not evidence.
type ResearchCandidate struct {
	ServerID        string   `json:"server_id"`
	ServerName      string   `json:"server_name"`
	ToolName        string   `json:"tool_name"`
	Description     string   `json:"description,omitempty"`
	Granted         bool     `json:"granted"`
	Score           int      `json:"score"`
	MatchedTerms    []string `json:"matched_terms,omitempty"`
	RequiredArgs    []string `json:"required_arguments,omitempty"`
	DeclaredArgs    []string `json:"declared_arguments,omitempty"`
}

// ToolResearchPlan proposes which discovered MCP capability could gather an
// observation for an inquiry. It never invokes a tool or creates arguments.
type ToolResearchPlan struct {
	ID             string              `json:"id"`
	QuestionID     string              `json:"question_id"`
	Target         arkea.Statement     `json:"target"`
	Decision       string              `json:"decision"`
	Selected       *ResearchCandidate `json:"selected,omitempty"`
	Candidates     []ResearchCandidate `json:"candidates,omitempty"`
	Reason         string              `json:"reason"`
	RequiresReview bool                `json:"requires_review"`
}

var researchStopWords = map[string]struct{}{
	"a": {}, "an": {}, "and": {}, "are": {}, "as": {}, "at": {}, "be": {},
	"by": {}, "for": {}, "from": {}, "in": {}, "is": {}, "it": {}, "of": {},
	"on": {}, "or": {}, "the": {}, "to": {}, "with": {}, "de": {}, "del": {},
	"la": {}, "las": {}, "el": {}, "los": {}, "un": {}, "una": {}, "y": {},
	"en": {}, "por": {}, "para": {}, "es": {}, "son": {}, "que": {},
}

// PlanResearch ranks only declared tool capabilities. It requires an exact
// local grant for selection; descriptions and schemas never create permission.
func (c *Client) PlanResearch(question arkea.InquiryQuestion) ToolResearchPlan {
	if c == nil {
		return emptyResearchPlan(question, "client-unavailable", "MCP client is unavailable")
	}
	c.mu.RLock()
	if c.closed {
		c.mu.RUnlock()
		return emptyResearchPlan(question, "client-unavailable", "MCP client is closed")
	}
	servers := make([]ServerDescriptor, 0, len(c.servers))
	grants := make(map[string]map[string]struct{}, len(c.grants))
	for id, server := range c.servers {
		servers = append(servers, cloneServerDescriptor(server.descriptor))
		grantSet := make(map[string]struct{}, len(c.grants[id]))
		for name := range c.grants[id] {
			grantSet[name] = struct{}{}
		}
		grants[id] = grantSet
	}
	c.mu.RUnlock()
	return BuildToolResearchPlan(question, servers, grants)
}

// BuildToolResearchPlan is pure and deterministic. It uses lexical overlap as
// a routing heuristic, not natural-language understanding or truth evaluation.
func BuildToolResearchPlan(
	question arkea.InquiryQuestion,
	servers []ServerDescriptor,
	grants map[string]map[string]struct{},
) ToolResearchPlan {
	if strings.TrimSpace(question.ID) == "" ||
		strings.TrimSpace(question.Target.Subject) == "" ||
		strings.TrimSpace(question.Target.Predicate) == "" ||
		strings.TrimSpace(question.Target.Object) == "" {
		return emptyResearchPlan(question, "invalid-inquiry", "Inquiry identity and a complete target relation are required")
	}
	queryTerms := researchTerms(strings.Join([]string{
		question.Target.Subject, question.Target.Predicate, question.Target.Object, question.Rationale,
	}, " "))
	if len(queryTerms) == 0 {
		return emptyResearchPlan(question, "insufficient-query", "The inquiry contains no discriminating terms for capability matching")
	}

	candidates := make([]ResearchCandidate, 0)
	for _, server := range servers {
		for _, tool := range server.Tools {
			declared, required := schemaArgumentNames(tool.InputSchema)
			candidateTerms := make(map[string]int)
			for _, term := range researchTerms(tool.Name) {
				candidateTerms[term] += 3
			}
			for _, term := range researchTerms(tool.Description) {
				candidateTerms[term] += 2
			}
			for _, term := range declared {
				for _, token := range researchTerms(term) {
					candidateTerms[token]++
				}
			}
			matched := make([]string, 0)
			score := 0
			for term := range queryTerms {
				if weight := candidateTerms[term]; weight > 0 {
					matched = append(matched, term)
					score += weight
				}
			}
			if score == 0 {
				continue
			}
			sort.Strings(matched)
			_, granted := grants[server.ServerID][tool.Name]
			candidates = append(candidates, ResearchCandidate{
				ServerID: server.ServerID, ServerName: server.Name,
				ToolName: tool.Name, Description: tool.Description, Granted: granted,
				Score: score, MatchedTerms: matched,
				RequiredArgs: required, DeclaredArgs: declared,
			})
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Score != candidates[j].Score {
			return candidates[i].Score > candidates[j].Score
		}
		if candidates[i].ServerID != candidates[j].ServerID {
			return candidates[i].ServerID < candidates[j].ServerID
		}
		return candidates[i].ToolName < candidates[j].ToolName
	})

	plan := ToolResearchPlan{
		QuestionID: question.ID, Target: question.Target,
		Candidates: candidates, RequiresReview: true,
	}
	switch {
	case len(candidates) == 0:
		plan.Decision = "no-match"
		plan.Reason = "No discovered tool capability shares discriminating terms with the inquiry"
	case !hasGrantedCandidate(candidates):
		plan.Decision = "permission-required"
		plan.Reason = "Matching capabilities exist, but none has an explicit local grant"
	default:
		top := -1
		var selected *ResearchCandidate
		tied := false
		for i := range candidates {
			if !candidates[i].Granted {
				continue
			}
			if candidates[i].Score > top {
				top, selected, tied = candidates[i].Score, &candidates[i], false
			} else if candidates[i].Score == top {
				tied = true
			}
		}
		if tied {
			plan.Decision = "ambiguous"
			plan.Reason = "Multiple granted capabilities have the same highest lexical match; no tool is selected"
		} else {
			copy := *selected
			plan.Selected = &copy
			plan.Decision = "candidate-selected"
			plan.Reason = "One granted capability has the highest lexical match; arguments and invocation still require explicit review"
		}
	}
	plan.ID = researchPlanDigest(plan)
	return plan
}

func emptyResearchPlan(question arkea.InquiryQuestion, decision, reason string) ToolResearchPlan {
	plan := ToolResearchPlan{
		QuestionID: question.ID, Target: question.Target,
		Decision: decision, Reason: reason, RequiresReview: true,
	}
	plan.ID = researchPlanDigest(plan)
	return plan
}

func hasGrantedCandidate(candidates []ResearchCandidate) bool {
	for _, candidate := range candidates {
		if candidate.Granted {
			return true
		}
	}
	return false
}

func researchTerms(value string) map[string]struct{} {
	terms := make(map[string]struct{})
	var token strings.Builder
	flush := func() {
		word := strings.ToLower(token.String())
		token.Reset()
		if len([]rune(word)) < 2 {
			return
		}
		if _, stop := researchStopWords[word]; !stop {
			terms[word] = struct{}{}
		}
	}
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			token.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return terms
}

func schemaArgumentNames(raw json.RawMessage) ([]string, []string) {
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	if json.Unmarshal(raw, &schema) != nil {
		return nil, nil
	}
	declared := make([]string, 0, len(schema.Properties))
	for name := range schema.Properties {
		declared = append(declared, name)
	}
	sort.Strings(declared)
	required := append([]string(nil), schema.Required...)
	sort.Strings(required)
	return declared, required
}

func researchPlanDigest(plan ToolResearchPlan) string {
	plan.ID = ""
	encoded, _ := json.Marshal(plan)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}
