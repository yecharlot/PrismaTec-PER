package arkea

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// InquiryMode distinguishes checking a prediction from actively seeking its
// refutation. Neither mode prescribes the value an observation must return.
type InquiryMode string

const (
	InquiryTestPrediction     InquiryMode = "test-prediction"
	InquirySeekCounterexample InquiryMode = "seek-counterexample"
)

// InquiryPath preserves the premises that caused a question to be generated.
type InquiryPath struct {
	HypothesisID string          `json:"hypothesis_id"`
	Premises     []ReasoningFact `json:"premises"`
}

// InquiryQuestion asks for an observation about one relation. The observer may
// return True, False, or Indeterminate; absence of an observation is not False.
type InquiryQuestion struct {
	ID           string        `json:"id"`
	Mode         InquiryMode   `json:"mode"`
	Target       Statement     `json:"target"`
	Paths        []InquiryPath `json:"paths"`
	EvidenceCIDs []string      `json:"evidence_cids"`
	Rationale    string        `json:"rationale"`
}

// ActiveInquiryPlan is a deterministic, bounded research agenda. It proposes
// questions only; it does not execute experiments or alter PER state.
type ActiveInquiryPlan struct {
	ID                   string            `json:"id"`
	HypothesesConsidered []string          `json:"hypotheses_considered"`
	UnresolvedHypotheses []string          `json:"unresolved_hypotheses,omitempty"`
	Questions            []InquiryQuestion `json:"questions"`
	Evaluations          int               `json:"evaluations"`
	Truncated            bool              `json:"truncated"`
}

// PlanActiveInquiries derives discriminating observations from supported
// composition hypotheses and current facts. Existing positive conclusions
// trigger falsification searches; missing or indeterminate conclusions trigger
// prediction tests; explicit negative conclusions suppress further queries.
const maxActiveInquiryEvaluations = 100000

func PlanActiveInquiries(
	hypotheses []CompositionHypothesis,
	facts []ReasoningFact,
	maxQuestions int,
) (ActiveInquiryPlan, error) {
	if len(hypotheses) == 0 || len(hypotheses) > 128 ||
		len(facts) > 2048 || maxQuestions < 1 || maxQuestions > 256 {
		return ActiveInquiryPlan{}, fmt.Errorf("arkea: active inquiry requires 1..128 hypotheses, at most 2048 facts, and 1..256 questions")
	}

	factMap := make(map[string]ReasoningFact, len(facts))
	for index, fact := range facts {
		if err := validateFact(fact); err != nil {
			return ActiveInquiryPlan{}, fmt.Errorf("arkea: inquiry fact %d: %w", index, err)
		}
		mergeFact(factMap, fact)
	}
	supportFacts, _ := reasoningSupportFacts(factMap)
	known := make(map[string]per.ZyrionValue, len(supportFacts))
	for _, fact := range supportFacts {
		known[statementKey(fact.Statement)] = fact.Value
	}

	type questionKey struct {
		mode   InquiryMode
		target string
	}
	questions := make(map[questionKey]*InquiryQuestion)
	considered := make([]string, 0, len(hypotheses))
	unresolved := make([]string, 0)
	seenHypotheses := make(map[string]struct{}, len(hypotheses))
	evaluations := 0
	truncated := false

	orderedHypotheses := append([]CompositionHypothesis(nil), hypotheses...)
	sort.Slice(orderedHypotheses, func(i, j int) bool {
		return orderedHypotheses[i].Candidate.ID < orderedHypotheses[j].Candidate.ID
	})
inquirySearch:
	for _, hypothesis := range orderedHypotheses {
		id := strings.TrimSpace(hypothesis.Candidate.ID)
		if id == "" {
			return ActiveInquiryPlan{}, fmt.Errorf("arkea: active inquiry hypothesis has no candidate ID")
		}
		if _, exists := seenHypotheses[id]; exists {
			return ActiveInquiryPlan{}, fmt.Errorf("arkea: duplicate active inquiry hypothesis %q", id)
		}
		seenHypotheses[id] = struct{}{}
		if hypothesis.Status != "indeterminate" || hypothesis.Value != per.ZyrionIndeterminate ||
			len(hypothesis.Counterexamples) != 0 {
			continue
		}
		if err := validateCompositionHypothesis(hypothesis); err != nil {
			return ActiveInquiryPlan{}, fmt.Errorf("arkea: hypothesis %q: %w", id, err)
		}
		considered = append(considered, id)
		foundPath := false
		firstPattern, secondPattern := hypothesis.Candidate.Premises[0], hypothesis.Candidate.Premises[1]
		for _, first := range supportFacts {
			if first.Value == per.ZyrionFalse {
				continue
			}
			firstBindings := make(map[string]string)
			if !unify(firstPattern, first.Statement, firstBindings) {
				continue
			}
			for _, second := range supportFacts {
				evaluations++
				if evaluations > maxActiveInquiryEvaluations {
					truncated = true
					break inquirySearch
				}
				if second.Value == per.ZyrionFalse {
					continue
				}
				bindings := cloneBindings(firstBindings)
				if !unify(secondPattern, second.Statement, bindings) {
					continue
				}
				value, err := per.ZyrionAnd(first.Value, second.Value)
				if err != nil {
					return ActiveInquiryPlan{}, err
				}
				if value == per.ZyrionFalse {
					continue
				}
				target, err := instantiate(hypothesis.Candidate.Conclusion, bindings)
				if err != nil {
					return ActiveInquiryPlan{}, err
				}
				state, observed := known[statementKey(target)]
				if observed && state == per.ZyrionFalse {
					continue
				}
				mode := InquiryTestPrediction
				rationale := "Observe this predicted relation independently; missing data is not treated as false."
				if observed && state == per.ZyrionTrue {
					mode = InquirySeekCounterexample
					rationale = "The relation is already observed positively; actively seek an explicit counterexample rather than collecting only confirming cases."
				}
				key := questionKey{mode: mode, target: statementKey(target)}
				question := questions[key]
				if question == nil {
					question = &InquiryQuestion{
						Mode: mode, Target: target, Rationale: rationale,
					}
					questions[key] = question
				}
				question.Paths = append(question.Paths, InquiryPath{
					HypothesisID: id,
					Premises:     []ReasoningFact{cloneFact(first), cloneFact(second)},
				})
				question.EvidenceCIDs = append(question.EvidenceCIDs, first.EvidenceCIDs...)
				question.EvidenceCIDs = append(question.EvidenceCIDs, second.EvidenceCIDs...)
				foundPath = true
			}
		}
		if !foundPath && !truncated {
			unresolved = append(unresolved, id)
		}
	}

	keys := make([]questionKey, 0, len(questions))
	for key := range questions {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].mode != keys[j].mode {
			return keys[i].mode < keys[j].mode
		}
		return keys[i].target < keys[j].target
	})
	questionLimitReached := len(keys) > maxQuestions
	if questionLimitReached {
		keys = keys[:maxQuestions]
	}
	plan := ActiveInquiryPlan{
		HypothesesConsidered: considered,
		UnresolvedHypotheses: unresolved,
		Questions:            make([]InquiryQuestion, 0, len(keys)),
		Evaluations:          min(evaluations, maxActiveInquiryEvaluations),
		Truncated:            truncated || questionLimitReached,
	}
	for _, key := range keys {
		question := *questions[key]
		sort.Slice(question.Paths, func(i, j int) bool {
			left := question.Paths[i].HypothesisID + "\x00" + factKey(question.Paths[i].Premises[0]) + "\x00" + factKey(question.Paths[i].Premises[1])
			right := question.Paths[j].HypothesisID + "\x00" + factKey(question.Paths[j].Premises[0]) + "\x00" + factKey(question.Paths[j].Premises[1])
			return left < right
		})
		question.EvidenceCIDs = uniqueSorted(question.EvidenceCIDs)
		question.ID = activeInquiryDigest(struct {
			Mode   InquiryMode   `json:"mode"`
			Target Statement     `json:"target"`
			Paths  []InquiryPath `json:"paths"`
		}{question.Mode, question.Target, question.Paths})
		plan.Questions = append(plan.Questions, question)
	}
	plan.ID = activeInquiryDigest(struct {
		Hypotheses  []string          `json:"hypotheses"`
		Unresolved  []string          `json:"unresolved"`
		Questions   []InquiryQuestion `json:"questions"`
		Evaluations int               `json:"evaluations"`
		Truncated   bool              `json:"truncated"`
	}{plan.HypothesesConsidered, plan.UnresolvedHypotheses, plan.Questions, plan.Evaluations, plan.Truncated})
	return plan, nil
}

func activeInquiryDigest(value any) string {
	encoded, _ := json.Marshal(value)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}
