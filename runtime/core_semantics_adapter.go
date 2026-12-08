package per

import "fmt"

// CoreEpistemicValue is PrismaTec-Core's epistemic profile.
// Its numeric values are intentionally distinct from PER's ZyrionValue:
// 0=Negated, 1=Unknown, 2=Affirmed.
type CoreEpistemicValue uint8

const (
	CoreEpistemicNegated CoreEpistemicValue = iota
	CoreEpistemicUnknown
	CoreEpistemicAffirmed
)

// Valid reports whether value belongs to PrismaTec-Core's epistemic domain.
func (value CoreEpistemicValue) Valid() bool {
	return value == CoreEpistemicNegated ||
		value == CoreEpistemicUnknown ||
		value == CoreEpistemicAffirmed
}

// AdaptCoreEpistemicValue explicitly maps a Core belief into PER's Zyrion profile.
// Core Safety is deliberately not accepted here; it is an independent domain.
func AdaptCoreEpistemicValue(value CoreEpistemicValue) (ZyrionValue, error) {
	switch value {
	case CoreEpistemicNegated:
		return ZyrionFalse, nil
	case CoreEpistemicUnknown:
		return ZyrionIndeterminate, nil
	case CoreEpistemicAffirmed:
		return ZyrionTrue, nil
	default:
		return ZyrionIndeterminate, fmt.Errorf("per: invalid PrismaTec-Core epistemic value %d", value)
	}
}

// CoreSafetyDisposition is PrismaTec-Core's independent safety domain.
// It must never be converted to or combined numerically with epistemic belief.
type CoreSafetyDisposition uint8

const (
	CoreSafetyOK CoreSafetyDisposition = iota
	CoreSafetyEscalate
	CoreSafetyBlock
)

// Valid reports whether disposition belongs to the Core safety domain.
func (disposition CoreSafetyDisposition) Valid() bool {
	return disposition == CoreSafetyOK ||
		disposition == CoreSafetyEscalate ||
		disposition == CoreSafetyBlock
}
