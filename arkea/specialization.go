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

// SpecializedEngine is an immutable executable specialization of one
// discovered relational hypothesis. It binds a rule and its provenance into
// a reusable engine contract; it does not generate arbitrary source code.
type SpecializedEngine struct {
	descriptor         EngineDescriptor
	rule               InferenceRule
	sourceCapabilities []string
	evidenceCIDs       []string
	fingerprint        string
	hypothesisValue    per.ZyrionValue
}

// SpecializationOptions bounds the evidence threshold required to compile a
// discovered hypothesis into an executable, still-unproven engine.
type SpecializationOptions struct {
	MinimumSupport int `json:"minimum_support"`
}

// SpecializeDiscoveredRule partially evaluates the generic reasoning engine
// with one induced transitivity rule. The result is executable but retains the
// hypothesis's Indeterminate epistemic status until independent validation.
func SpecializeDiscoveredRule(
	discovered DiscoveredRule,
	sourceCapabilities []string,
	options SpecializationOptions,
) (SpecializedEngine, error) {
	if options.MinimumSupport < 2 || options.MinimumSupport > 10000 {
		return SpecializedEngine{}, fmt.Errorf("arkea: specialization minimum support must be within 2..10000")
	}
	if discovered.Status != "indeterminate" || discovered.Value != per.ZyrionIndeterminate ||
		len(discovered.Counterexamples) != 0 {
		return SpecializedEngine{}, fmt.Errorf("arkea: only uncontradicted indeterminate hypotheses can be specialized")
	}
	if err := validateInducedRuleEvidence(discovered); err != nil {
		return SpecializedEngine{}, err
	}
	if discovered.Support < options.MinimumSupport {
		return SpecializedEngine{}, fmt.Errorf("arkea: discovered rule does not meet the specialization support threshold")
	}
	if err := validateInducedTransitivity(discovered.Candidate); err != nil {
		return SpecializedEngine{}, err
	}
	for _, source := range sourceCapabilities {
		if strings.TrimSpace(source) == "" {
			return SpecializedEngine{}, fmt.Errorf("arkea: empty source capability")
		}
	}
	sources := uniqueSorted(sourceCapabilities)
	if len(sources) < 2 {
		return SpecializedEngine{}, fmt.Errorf("arkea: specialization requires at least two distinct source capabilities")
	}
	evidence := uniqueSorted(discovered.EvidenceCIDs)
	if len(evidence) == 0 {
		return SpecializedEngine{}, fmt.Errorf("arkea: specialization evidence is empty")
	}
	rule := cloneInferenceRule(discovered.Candidate)
	payload, err := json.Marshal(struct {
		Rule     InferenceRule `json:"rule"`
		Sources  []string      `json:"sources"`
		Evidence []string      `json:"evidence"`
		Support  int           `json:"support"`
	}{rule, sources, evidence, discovered.Support})
	if err != nil {
		return SpecializedEngine{}, fmt.Errorf("arkea: encode specialized engine: %w", err)
	}
	digest := sha256.Sum256(payload)
	fingerprint := hex.EncodeToString(digest[:])
	predicate := rule.Premises[0].Predicate
	descriptor := EngineDescriptor{
		ID:      "arkea-specialized:" + fingerprint,
		Version: 1,
		Nature:  NatureRelationalInference,
		Capabilities: []string{
			"horn-closure",
			"zyrion",
			"transitivity:" + predicate,
		},
		RequiredInputs: []string{"facts", "root-cid", "version"},
		Produces:       []string{"facts", "derivations", "contradictions"},
		Constraints: []string{
			"hypothesis-status:indeterminate",
			"bounded-recursive-reasoning",
			"no-per-state-mutation",
		},
		EvidenceCIDs:       evidence,
		SourceCapabilities: sources,
	}
	sort.Strings(descriptor.Capabilities)
	return SpecializedEngine{
		descriptor:         descriptor,
		rule:               rule,
		sourceCapabilities: sources,
		evidenceCIDs:       evidence,
		fingerprint:        fingerprint,
		hypothesisValue:    per.ZyrionIndeterminate,
	}, nil
}

// Descriptor returns a defensive copy of the implementation-independent
// contract exposed by this specialized engine.
func (e SpecializedEngine) Descriptor() EngineDescriptor {
	out := e.descriptor
	out.Capabilities = append([]string(nil), e.descriptor.Capabilities...)
	out.RequiredInputs = append([]string(nil), e.descriptor.RequiredInputs...)
	out.Produces = append([]string(nil), e.descriptor.Produces...)
	out.Constraints = append([]string(nil), e.descriptor.Constraints...)
	out.EvidenceCIDs = append([]string(nil), e.descriptor.EvidenceCIDs...)
	out.SourceCapabilities = append([]string(nil), e.descriptor.SourceCapabilities...)
	return out
}

// Fingerprint identifies the deterministic specialization artifact.
func (e SpecializedEngine) Fingerprint() string { return e.fingerprint }

// HypothesisValue exposes the epistemic status of the induced rule.
func (e SpecializedEngine) HypothesisValue() per.ZyrionValue { return e.hypothesisValue }

// Execute applies the bound rule to a caller-provided immutable reasoning
// scope. The caller must supply the PER identity/version being observed.
// Execution never commits state or upgrades the hypothesis to True.
func (e SpecializedEngine) Execute(
	ctx context.Context,
	rootCID per.RootCID,
	version uint64,
	facts []ReasoningFact,
	options ReasoningOptions,
) (ReasoningResult, error) {
	if e.fingerprint == "" || e.hypothesisValue != per.ZyrionIndeterminate {
		return ReasoningResult{}, fmt.Errorf("arkea: invalid specialized engine state")
	}
	result, err := Reason(ctx, ReasoningRequest{
		RootCID:         rootCID,
		ObservedVersion: version,
		Facts:           facts,
		Rules:           []InferenceRule{cloneInferenceRule(e.rule)},
		Options:         options,
	})
	if err != nil {
		return ReasoningResult{}, err
	}

	// A hypothesis is not a proven inference law. Combine its epistemic value
	// with every derived conclusion so True premises cannot turn an unvalidated
	// rule into a True conclusion.
	rebuilt := make(map[string]ReasoningFact, len(facts)+len(result.Derivations))
	for _, fact := range facts {
		mergeFact(rebuilt, fact)
	}
	for index := range result.Derivations {
		derivation := &result.Derivations[index]
		value, err := per.ZyrionAnd(derivation.Conclusion.Value, e.hypothesisValue)
		if err != nil {
			return ReasoningResult{}, err
		}
		derivation.Conclusion.Value = value
		mergeFact(rebuilt, derivation.Conclusion)
	}
	result.Facts, result.Contradictions = reasoningSupportFacts(rebuilt)
	return result, nil
}

func validateInducedTransitivity(rule InferenceRule) error {
	if err := validateInferenceRule(rule); err != nil {
		return err
	}
	if len(rule.Premises) != 2 {
		return fmt.Errorf("arkea: specialization currently accepts only binary transitivity hypotheses")
	}
	first, second, conclusion := rule.Premises[0], rule.Premises[1], rule.Conclusion
	predicate := first.Predicate
	if strings.TrimSpace(predicate) == "" ||
		second.Predicate != predicate || conclusion.Predicate != predicate ||
		first.Subject != "$x" || first.Object != "$y" ||
		second.Subject != "$y" || second.Object != "$z" ||
		conclusion.Subject != "$x" || conclusion.Object != "$z" {
		return fmt.Errorf("arkea: discovered rule is not a supported transitivity structure")
	}
	return nil
}

func cloneInferenceRule(rule InferenceRule) InferenceRule {
	rule.Premises = append([]Pattern(nil), rule.Premises...)
	return rule
}

// validateInducedRuleEvidence checks the internal consistency of the supplied
// discovery record. It cannot authenticate the referenced external evidence.
func validateInducedRuleEvidence(discovered DiscoveredRule) error {
	if len(discovered.EvidenceCIDs) == 0 || len(discovered.Examples) == 0 {
		return fmt.Errorf("arkea: discovered rule requires examples and evidence provenance")
	}
	knownEvidence := make(map[string]struct{}, len(discovered.EvidenceCIDs))
	for _, cid := range discovered.EvidenceCIDs {
		if strings.TrimSpace(cid) == "" {
			return fmt.Errorf("arkea: discovered rule contains empty evidence reference")
		}
		knownEvidence[cid] = struct{}{}
	}
	seenChains := make(map[string]struct{}, len(discovered.Examples))
	for index, example := range discovered.Examples {
		if err := validateFact(example.First); err != nil {
			return fmt.Errorf("arkea: discovery example %d first premise: %w", index, err)
		}
		if err := validateFact(example.Second); err != nil {
			return fmt.Errorf("arkea: discovery example %d second premise: %w", index, err)
		}
		if example.First.Value == per.ZyrionFalse || example.Second.Value == per.ZyrionFalse {
			return fmt.Errorf("arkea: discovery example %d uses a false premise", index)
		}
		first, second := example.First.Statement, example.Second.Statement
		expected := Statement{Subject: first.Subject, Predicate: first.Predicate, Object: second.Object}
		if first.Predicate != second.Predicate || first.Object != second.Subject ||
			first.Subject == second.Object || example.Conclusion != expected {
			return fmt.Errorf("arkea: discovery example %d is not a valid relational chain", index)
		}
		key := factKey(example.First) + "\x00" + factKey(example.Second)
		if _, exists := seenChains[key]; exists {
			return fmt.Errorf("arkea: duplicate discovery example %d", index)
		}
		seenChains[key] = struct{}{}
		for _, cid := range append(append([]string(nil), example.First.EvidenceCIDs...), example.Second.EvidenceCIDs...) {
			if _, exists := knownEvidence[cid]; !exists {
				return fmt.Errorf("arkea: discovery evidence summary omits reference %q", cid)
			}
		}
	}
	if discovered.Support != len(seenChains) {
		return fmt.Errorf("arkea: discovery support does not match distinct validated examples")
	}
	return nil
}
