package main

import (
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestSimulatorRunsRealARKEAReasoningAndPERTransitions(t *testing.T) {
	s, err := newSimulator()
	if err != nil {
		t.Fatal(err)
	}

	first, err := s.run(false)
	if err != nil {
		t.Fatal(err)
	}
	if first.Version != 1 || first.PreviousVersion != 0 || first.TransitionHash == "" {
		t.Fatalf("first PER transition not committed: %+v", first)
	}
	if first.Validation.Decision != "GATHER_EVIDENCE" || first.Validation.Value != per.ZyrionIndeterminate.String() {
		t.Fatalf("missing external evidence was not preserved: %+v", first.Validation)
	}
	if !hasDerived(first, "warehouse-a", "warehouse-d", per.ZyrionTrue.String()) {
		t.Fatalf("expected recursive true derivation A -> D: %+v", first.Derivations)
	}
	if !hasDerived(first, "warehouse-x", "warehouse-z", per.ZyrionIndeterminate.String()) {
		t.Fatalf("expected indeterminate derivation X -> Z: %+v", first.Derivations)
	}

	second, err := s.run(true)
	if err != nil {
		t.Fatal(err)
	}
	if second.Version != 2 || second.PreviousVersion != 1 || second.RootCID != first.RootCID {
		t.Fatalf("PER identity or version continuity broken: first=%+v second=%+v", first, second)
	}
	if second.Validation.Decision != "ACCEPT" || second.Validation.Value != per.ZyrionTrue.String() {
		t.Fatalf("explicit evidence did not change the validation outcome: %+v", second.Validation)
	}
	if !hasDerived(second, "warehouse-x", "warehouse-z", per.ZyrionTrue.String()) {
		t.Fatalf("new evidence did not enable true derivation X -> Z: %+v", second.Derivations)
	}
	if len(second.History) != 2 || second.History[1].Hash == second.History[0].Hash {
		t.Fatalf("PER causal history was not extended: %+v", second.History)
	}
}

func hasDerived(result response, subject, object, value string) bool {
	for _, d := range result.Derivations {
		if d.Conclusion.Subject == subject && d.Conclusion.Object == object && d.Value == value {
			return true
		}
	}
	return false
}
