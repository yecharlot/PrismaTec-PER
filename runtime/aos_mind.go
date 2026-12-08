package per

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
)

// MindRules converts validated declarative AOS rules into the native PER
// Zyrion rule representation. It creates no authority and executes no rule.
func (manifest AOSManifest) MindRules() ([]MindRule, error) {
	if err := manifest.Validate(); err != nil {
		return nil, err
	}
	rules := make([]MindRule, 0)
	for _, organism := range manifest.Organisms {
		for _, declaration := range organism.Rules {
			rule := ZyrionRule{
				ID:        organism.OID + "/" + declaration.ID,
				ThenValue: "",
			}
			value, err := aosRuleValueString(declaration.ThenValue)
			if err != nil {
				return nil, fmt.Errorf("per: AOS rule %q then value: %w", declaration.ID, err)
			}
			rule.ThenValue = value
			if len(declaration.ThenOnIndeterminate) > 0 {
				indeterminateValue, err := aosRuleValueString(declaration.ThenOnIndeterminate)
				if err != nil {
					return nil, fmt.Errorf("per: AOS rule %q indeterminate value: %w", declaration.ID, err)
				}
				rule.ThenOnIndeterminate = &indeterminateValue
			}
			for _, condition := range declaration.When {
				var expected any
				if len(condition.Value) > 0 {
					expected, err = aosRuleExpectedValue(condition.Value)
					if err != nil {
						return nil, fmt.Errorf("per: AOS rule %q condition %q: %w", declaration.ID, condition.Path, err)
					}
				}
				rule.Conditions = append(rule.Conditions, ZyrionCondition{
					Path: condition.Path, Operator: condition.Op, Expected: expected,
				})
			}
			rules = append(rules, MindRule{Rule: rule, TargetPath: declaration.ThenPath})
		}
	}
	return rules, nil
}

// EvaluateAOSManifestMind evaluates a manifest's declarative rules against one
// immutable entity snapshot and its Core beliefs. The manifest and every belief
// must identify the same persistent organism. All proposals remain uncommitted.
func EvaluateAOSManifestMind(
	ctx context.Context,
	snapshot Snapshot,
	manifest AOSManifest,
	beliefs []CoreBelief,
	options MindOptions,
) (MindEvaluation, error) {
	if err := manifest.Validate(); err != nil {
		return MindEvaluation{}, err
	}
	if len(beliefs) == 0 {
		return MindEvaluation{}, fmt.Errorf("per: AOS Mind evaluation requires Core beliefs")
	}
	for index, belief := range beliefs {
		if belief.RootCID != manifest.RootCID {
			return MindEvaluation{}, fmt.Errorf("per: AOS belief %d belongs to a different RootCID", index)
		}
	}
	rules, err := manifest.MindRules()
	if err != nil {
		return MindEvaluation{}, err
	}
	return EvaluateMind(ctx, snapshot, beliefs, rules, options)
}

func aosRuleExpectedValue(raw json.RawMessage) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	switch number := value.(type) {
	case json.Number:
		if integer, err := number.Int64(); err == nil {
			return integer, nil
		}
		floating, err := number.Float64()
		if err != nil {
			return nil, err
		}
		return floating, nil
	default:
		return value, nil
	}
}

func aosRuleValueString(raw json.RawMessage) (string, error) {
	value, err := aosRuleExpectedValue(raw)
	if err != nil {
		return "", err
	}
	switch typed := value.(type) {
	case string:
		return typed, nil
	case bool:
		return strconv.FormatBool(typed), nil
	case int64:
		return strconv.FormatInt(typed, 10), nil
	case float64:
		return strconv.FormatFloat(typed, 'g', -1, 64), nil
	case nil:
		return "null", nil
	default:
		encoded, marshalErr := json.Marshal(typed)
		if marshalErr != nil {
			return "", marshalErr
		}
		return string(encoded), nil
	}
}
