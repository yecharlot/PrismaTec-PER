package arkea

import (
	"fmt"
	"sort"
	"strings"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// CompositionExample is an observed two-edge path together with an observed
// relation connecting its endpoints. The conclusion is evidence, not a guess.
type CompositionExample struct {
	First      ReasoningFact `json:"first"`
	Second     ReasoningFact `json:"second"`
	Conclusion ReasoningFact `json:"conclusion"`
}

// CompositionHypothesis describes a candidate Horn rule
// p(x,y) AND q(y,z) => r(x,z). It is never installed automatically.
type CompositionHypothesis struct {
	Candidate       InferenceRule        `json:"candidate"`
	Status          string               `json:"status"`
	Value           per.ZyrionValue      `json:"value"`
	Support         int                  `json:"support"`
	Examples        []CompositionExample `json:"examples"`
	Counterexamples []CompositionExample `json:"counterexamples,omitempty"`
	EvidenceCIDs    []string             `json:"evidence_cids,omitempty"`
	Limitations     []string             `json:"limitations"`
}

// DiscoverCompositions induces bounded binary relational-composition rules
// from observed paths whose endpoints are independently observed to satisfy
// a third relation. Missing conclusions are not treated as false.
func DiscoverCompositions(facts []ReasoningFact, options RuleDiscoveryOptions) ([]CompositionHypothesis, error) {
	if len(facts) > 2048 {
		return nil, fmt.Errorf("arkea: composition discovery is limited to 2048 observations")
	}
	if options.MinSupport < 2 || options.MinSupport > 10000 ||
		options.MaxCandidates < 1 || options.MaxCandidates > 1024 {
		return nil, fmt.Errorf("arkea: composition discovery requires min_support 2..10000 and max_candidates 1..1024")
	}
	merged := make(map[string]ReasoningFact, len(facts))
	for i, fact := range facts {
		if err := validateFact(fact); err != nil {
			return nil, fmt.Errorf("arkea: composition fact %d: %w", i, err)
		}
		mergeFact(merged, fact)
	}
	ordered := make([]ReasoningFact, 0, len(merged))
	for _, fact := range merged {
		ordered = append(ordered, fact)
	}
	sort.Slice(ordered, func(i, j int) bool { return factKey(ordered[i]) < factKey(ordered[j]) })

	type endpoint struct{ subject, object string }
	positive := make(map[endpoint][]ReasoningFact)
	negative := make(map[endpoint][]ReasoningFact)
	for _, fact := range ordered {
		key := endpoint{fact.Statement.Subject, fact.Statement.Object}
		switch fact.Value {
		case per.ZyrionTrue:
			positive[key] = append(positive[key], fact)
		case per.ZyrionFalse:
			negative[key] = append(negative[key], fact)
		}
	}
	type groupKey struct{ first, second, conclusion string }
	groups := make(map[groupKey]*CompositionHypothesis)
	seen := make(map[groupKey]map[string]struct{})
	for _, first := range ordered {
		if first.Value == per.ZyrionFalse { continue }
		for _, second := range ordered {
			if second.Value == per.ZyrionFalse || first.Statement.Object != second.Statement.Subject ||
				first.Statement.Subject == second.Statement.Object { continue }
			key := endpoint{first.Statement.Subject, second.Statement.Object}
			for _, conclusion := range positive[key] {
				group := groupKey{first.Statement.Predicate, second.Statement.Predicate, conclusion.Statement.Predicate}
				item := groups[group]
				if item == nil {
					id := "induced-composition:" + group.first + "+" + group.second + "->" + group.conclusion
					item = &CompositionHypothesis{
						Candidate: InferenceRule{ID:id,
							Premises: []Pattern{
								{Subject:"$x", Predicate:group.first, Object:"$y"},
								{Subject:"$y", Predicate:group.second, Object:"$z"},
							},
							Conclusion: Pattern{Subject:"$x", Predicate:group.conclusion, Object:"$z"},
						},
						Status:"indeterminate", Value:per.ZyrionIndeterminate,
						Limitations:[]string{
							"induced from a bounded finite observation set",
							"support counts distinct observed paths, not independent evidence",
							"observed association does not establish causation or universal validity",
							"requires independent validation before use",
						},
					}
					groups[group] = item
					seen[group] = make(map[string]struct{})
				}
				exampleKey := factKey(first)+"\x00"+factKey(second)+"\x00"+factKey(conclusion)
				if _, ok := seen[group][exampleKey]; ok { continue }
				seen[group][exampleKey] = struct{}{}
				item.Examples = append(item.Examples, CompositionExample{
					First:cloneFact(first), Second:cloneFact(second), Conclusion:cloneFact(conclusion),
				})
			}
		}
	}
	keys := make([]groupKey,0,len(groups))
	for key := range groups {
		if len(groups[key].Examples) >= options.MinSupport { keys=append(keys,key) }
	}
	sort.Slice(keys,func(i,j int)bool{
		left:=keys[i].first+"\x00"+keys[i].second+"\x00"+keys[i].conclusion
		right:=keys[j].first+"\x00"+keys[j].second+"\x00"+keys[j].conclusion
		return left<right
	})
	if len(keys)>options.MaxCandidates { keys=keys[:options.MaxCandidates] }
	out:=make([]CompositionHypothesis,0,len(keys))
	for _, key:=range keys {
		item:=groups[key]
		evidence:=make([]string,0)
		for _,example:=range item.Examples {
			evidence=append(evidence,example.First.EvidenceCIDs...)
			evidence=append(evidence,example.Second.EvidenceCIDs...)
			evidence=append(evidence,example.Conclusion.EvidenceCIDs...)
			endpointKey:=endpoint{example.Conclusion.Statement.Subject,example.Conclusion.Statement.Object}
			for _,negative:=range negative[endpointKey] {
				if negative.Statement.Predicate!=key.conclusion { continue }
				item.Counterexamples=append(item.Counterexamples,CompositionExample{
					First:cloneFact(example.First),Second:cloneFact(example.Second),Conclusion:cloneFact(negative),
				})
				evidence=append(evidence,negative.EvidenceCIDs...)
			}
		}
		item.Support=len(item.Examples)
		item.EvidenceCIDs=uniqueSorted(evidence)
		if len(item.Counterexamples)>0 {
			item.Status="contradicted"
			item.Value=per.ZyrionFalse
		}
		sort.Slice(item.Examples,func(i,j int)bool{
			left:=factKey(item.Examples[i].First)+"\x00"+factKey(item.Examples[i].Second)+"\x00"+factKey(item.Examples[i].Conclusion)
			right:=factKey(item.Examples[j].First)+"\x00"+factKey(item.Examples[j].Second)+"\x00"+factKey(item.Examples[j].Conclusion)
			return left<right
		})
		out=append(out,*item)
	}
	sort.Slice(out,func(i,j int)bool{return strings.Compare(out[i].Candidate.ID,out[j].Candidate.ID)<0})
	return out,nil
}
