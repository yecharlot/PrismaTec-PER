package arkea

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// SpecializedCompositionEngine binds one induced cross-predicate composition
// into the existing relational reasoning engine. It is executable, not proven.
type SpecializedCompositionEngine struct {
	descriptor      EngineDescriptor
	rule            InferenceRule
	fingerprint     string
	evidenceCIDs    []string
	sourceAbilities []string
}

func SpecializeCompositionHypothesis(
	hypothesis CompositionHypothesis,
	sourceCapabilities []string,
	options SpecializationOptions,
) (SpecializedCompositionEngine, error) {
	if options.MinimumSupport < 2 || options.MinimumSupport > 10000 {
		return SpecializedCompositionEngine{}, fmt.Errorf("arkea: specialization minimum support must be within 2..10000")
	}
	if hypothesis.Status != "indeterminate" || hypothesis.Value != per.ZyrionIndeterminate ||
		len(hypothesis.Counterexamples) != 0 {
		return SpecializedCompositionEngine{}, fmt.Errorf("arkea: only uncontradicted indeterminate composition hypotheses can be specialized")
	}
	if hypothesis.Support < options.MinimumSupport {
		return SpecializedCompositionEngine{}, fmt.Errorf("arkea: composition hypothesis does not meet the specialization support threshold")
	}
	if err := validateCompositionHypothesis(hypothesis); err != nil {
		return SpecializedCompositionEngine{}, err
	}
	for _, source := range sourceCapabilities {
		if strings.TrimSpace(source) == "" {
			return SpecializedCompositionEngine{}, fmt.Errorf("arkea: empty source capability")
		}
	}
	sources := uniqueSorted(sourceCapabilities)
	if len(sources) < 2 {
		return SpecializedCompositionEngine{}, fmt.Errorf("arkea: specialization requires at least two distinct source capabilities")
	}
	evidence := uniqueSorted(hypothesis.EvidenceCIDs)
	if len(evidence) == 0 {
		return SpecializedCompositionEngine{}, fmt.Errorf("arkea: composition specialization evidence is empty")
	}
	rule := cloneInferenceRule(hypothesis.Candidate)
	payload, err := json.Marshal(struct {
		Rule     InferenceRule `json:"rule"`
		Sources  []string      `json:"sources"`
		Evidence []string      `json:"evidence"`
		Support  int           `json:"support"`
	}{rule, sources, evidence, hypothesis.Support})
	if err != nil {
		return SpecializedCompositionEngine{}, fmt.Errorf("arkea: encode composition engine: %w", err)
	}
	digest := sha256.Sum256(payload)
	fingerprint := hex.EncodeToString(digest[:])
	descriptor := EngineDescriptor{
		ID:      "arkea-composition:" + fingerprint,
		Version: 1,
		Nature:  NatureRelationalInference,
		Capabilities: []string{
			"horn-closure",
			"zyrion",
			"composition:" + rule.Premises[0].Predicate + "+" + rule.Premises[1].Predicate + "->" + rule.Conclusion.Predicate,
		},
		RequiredInputs: []string{"facts", "root-cid", "version"},
		Produces:       []string{"facts", "derivations", "contradictions"},
		Constraints: []string{
			"hypothesis-status:indeterminate",
			"bounded-recursive-reasoning",
			"no-per-state-mutation",
			"binary-cross-predicate-composition",
		},
		EvidenceCIDs: evidence, SourceCapabilities: sources,
	}
	sort.Strings(descriptor.Capabilities)
	return SpecializedCompositionEngine{
		descriptor: descriptor, rule: rule, fingerprint: fingerprint,
		evidenceCIDs: evidence, sourceAbilities: sources,
	}, nil
}

func validateCompositionHypothesis(hypothesis CompositionHypothesis) error {
	rule := hypothesis.Candidate
	if err := validateInferenceRule(rule); err != nil {
		return err
	}
	if len(rule.Premises) != 2 {
		return fmt.Errorf("arkea: composition specialization requires exactly two premises")
	}
	first, second, conclusion := rule.Premises[0], rule.Premises[1], rule.Conclusion
	if first.Subject != "$x" || first.Object != "$y" ||
		second.Subject != "$y" || second.Object != "$z" ||
		conclusion.Subject != "$x" || conclusion.Object != "$z" ||
		first.Predicate == second.Predicate || first.Predicate == "" ||
		second.Predicate == "" || conclusion.Predicate == "" {
		return fmt.Errorf("arkea: discovered rule is not a supported cross-predicate composition")
	}
	expectedID := "induced-composition:" + first.Predicate + "+" + second.Predicate + "->" + conclusion.Predicate
	if rule.ID != expectedID {
		return fmt.Errorf("arkea: composition candidate identity does not match its rule")
	}
	if len(hypothesis.Examples) == 0 || hypothesis.Support != len(hypothesis.Examples) {
		return fmt.Errorf("arkea: composition support does not match its examples")
	}
	knownEvidence := make(map[string]struct{}, len(hypothesis.EvidenceCIDs))
	for _, cid := range hypothesis.EvidenceCIDs {
		if strings.TrimSpace(cid) == "" {
			return fmt.Errorf("arkea: composition hypothesis contains empty evidence reference")
		}
		knownEvidence[cid] = struct{}{}
	}
	seen := make(map[string]struct{}, len(hypothesis.Examples))
	observedEvidence := make([]string, 0)
	for index, example := range hypothesis.Examples {
		for _, fact := range []ReasoningFact{example.First, example.Second, example.Conclusion} {
			if err := validateFact(fact); err != nil {
				return fmt.Errorf("arkea: composition example %d: %w", index, err)
			}
		}
		if example.First.Value == per.ZyrionFalse || example.Second.Value == per.ZyrionFalse ||
			example.Conclusion.Value != per.ZyrionTrue {
			return fmt.Errorf("arkea: composition example %d has unsupported truth values", index)
		}
		a, b, c := example.First.Statement, example.Second.Statement, example.Conclusion.Statement
		if a.Predicate != first.Predicate || b.Predicate != second.Predicate ||
			c.Predicate != conclusion.Predicate || a.Object != b.Subject ||
			a.Subject != c.Subject || b.Object != c.Object ||
			a.Subject == b.Object {
			return fmt.Errorf("arkea: composition example %d does not instantiate the candidate rule", index)
		}
		key := factKey(example.First) + "\x00" + factKey(example.Second) + "\x00" + factKey(example.Conclusion)
		if _, exists := seen[key]; exists {
			return fmt.Errorf("arkea: duplicate composition example %d", index)
		}
		seen[key] = struct{}{}
		for _, references := range [][]string{example.First.EvidenceCIDs, example.Second.EvidenceCIDs, example.Conclusion.EvidenceCIDs} {
			if len(references) == 0 {
				return fmt.Errorf("arkea: composition example %d contains a fact without evidence provenance", index)
			}
			for _, cid := range references {
				if _, exists := knownEvidence[cid]; !exists {
					return fmt.Errorf("arkea: composition evidence summary omits reference %q", cid)
				}
				observedEvidence = append(observedEvidence, cid)
			}
		}
	}
	for index, example := range hypothesis.Counterexamples {
		for _, fact := range []ReasoningFact{example.First, example.Second, example.Conclusion} {
			if err := validateFact(fact); err != nil {
				return fmt.Errorf("arkea: composition counterexample %d: %w", index, err)
			}
		}
		a, b, c := example.First.Statement, example.Second.Statement, example.Conclusion.Statement
		if example.First.Value != per.ZyrionTrue || example.Second.Value != per.ZyrionTrue ||
			example.Conclusion.Value != per.ZyrionFalse || a.Predicate != first.Predicate ||
			b.Predicate != second.Predicate || c.Predicate != conclusion.Predicate ||
			a.Object != b.Subject || a.Subject != c.Subject || b.Object != c.Object ||
			a.Subject == b.Object {
			return fmt.Errorf("arkea: composition counterexample %d does not refute the candidate rule", index)
		}
		for _, references := range [][]string{example.First.EvidenceCIDs, example.Second.EvidenceCIDs, example.Conclusion.EvidenceCIDs} {
			if len(references) == 0 {
				return fmt.Errorf("arkea: composition counterexample %d contains a fact without evidence provenance", index)
			}
			for _, cid := range references {
				if _, exists := knownEvidence[cid]; !exists {
					return fmt.Errorf("arkea: composition evidence summary omits counterexample reference %q", cid)
				}
				observedEvidence = append(observedEvidence, cid)
			}
		}
	}
	if !equalStrings(uniqueSorted(observedEvidence), uniqueSorted(hypothesis.EvidenceCIDs)) {
		return fmt.Errorf("arkea: composition evidence summary does not exactly match example provenance")
	}
	return nil
}

func (e SpecializedCompositionEngine) Descriptor() EngineDescriptor {
	out := e.descriptor
	out.Capabilities = append([]string(nil), e.descriptor.Capabilities...)
	out.RequiredInputs = append([]string(nil), e.descriptor.RequiredInputs...)
	out.Produces = append([]string(nil), e.descriptor.Produces...)
	out.Constraints = append([]string(nil), e.descriptor.Constraints...)
	out.EvidenceCIDs = append([]string(nil), e.descriptor.EvidenceCIDs...)
	out.SourceCapabilities = append([]string(nil), e.descriptor.SourceCapabilities...)
	return out
}

func (e SpecializedCompositionEngine) Fingerprint() string { return e.fingerprint }
func (e SpecializedCompositionEngine) HypothesisValue() per.ZyrionValue {
	return per.ZyrionIndeterminate
}

func (e SpecializedCompositionEngine) Execute(
	ctx context.Context,
	rootCID per.RootCID,
	version uint64,
	facts []ReasoningFact,
	options ReasoningOptions,
) (ReasoningResult, error) {
	if e.fingerprint == "" || len(e.rule.Premises) != 2 {
		return ReasoningResult{}, fmt.Errorf("arkea: invalid specialized composition engine state")
	}
	result, err := Reason(ctx, ReasoningRequest{
		RootCID: rootCID, ObservedVersion: version, Facts: facts,
		Rules: []InferenceRule{cloneInferenceRule(e.rule)}, Options: options,
	})
	if err != nil {
		return ReasoningResult{}, err
	}
	rebuilt := make(map[string]ReasoningFact, len(facts)+len(result.Derivations))
	for _, fact := range facts {
		mergeFact(rebuilt, fact)
	}
	for index := range result.Derivations {
		derivation := &result.Derivations[index]
		value, err := per.ZyrionAnd(derivation.Conclusion.Value, per.ZyrionIndeterminate)
		if err != nil {
			return ReasoningResult{}, err
		}
		derivation.Conclusion.Value = value
		mergeFact(rebuilt, derivation.Conclusion)
	}
	result.Facts, result.Contradictions = reasoningSupportFacts(rebuilt)
	return result, nil
}
