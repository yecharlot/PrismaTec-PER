package per

import "testing"

func TestAdaptCoreEpistemicValue(t *testing.T) {
	tests := []struct {
		name  string
		input CoreEpistemicValue
		want  ZyrionValue
	}{
		{"negated maps to false", CoreEpistemicNegated, ZyrionFalse},
		{"unknown maps to indeterminate", CoreEpistemicUnknown, ZyrionIndeterminate},
		{"affirmed maps to true", CoreEpistemicAffirmed, ZyrionTrue},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := AdaptCoreEpistemicValue(test.input)
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Fatalf("got %d, want %d", got, test.want)
			}
		})
	}
}

func TestAdaptCoreEpistemicValueRejectsOutOfDomain(t *testing.T) {
	if _, err := AdaptCoreEpistemicValue(CoreEpistemicValue(3)); err == nil {
		t.Fatal("invalid Core epistemic value was accepted")
	}
}

func TestCoreSafetyDispositionIsIndependentDomain(t *testing.T) {
	tests := []struct {
		value CoreSafetyDisposition
		valid bool
	}{
		{CoreSafetyOK, true},
		{CoreSafetyEscalate, true},
		{CoreSafetyBlock, true},
		{CoreSafetyDisposition(3), false},
	}
	for _, test := range tests {
		if got := test.value.Valid(); got != test.valid {
			t.Errorf("CoreSafetyDisposition(%d).Valid()=%v, want %v", test.value, got, test.valid)
		}
	}
	// In particular, SafetyBlock (numeric 2) is not an epistemic belief.
	// The adapter accepts only CoreEpistemicValue, keeping the domains distinct.
}
