package per

import "fmt"

// ZyrionNot applies strong Kleene negation.
func ZyrionNot(value ZyrionValue) (ZyrionValue, error) {
	switch value {
	case ZyrionFalse:
		return ZyrionTrue, nil
	case ZyrionTrue:
		return ZyrionFalse, nil
	case ZyrionIndeterminate:
		return ZyrionIndeterminate, nil
	default:
		return ZyrionIndeterminate, fmt.Errorf("per: invalid Zyrion operand %d", value)
	}
}

// ZyrionAnd applies strong Kleene conjunction. False is decisive;
// otherwise an indeterminate operand keeps the result indeterminate.
func ZyrionAnd(left, right ZyrionValue) (ZyrionValue, error) {
	if !left.Valid() {
		return ZyrionIndeterminate, fmt.Errorf("per: invalid left Zyrion operand %d", left)
	}
	if !right.Valid() {
		return ZyrionIndeterminate, fmt.Errorf("per: invalid right Zyrion operand %d", right)
	}
	if left == ZyrionFalse || right == ZyrionFalse {
		return ZyrionFalse, nil
	}
	if left == ZyrionTrue && right == ZyrionTrue {
		return ZyrionTrue, nil
	}
	return ZyrionIndeterminate, nil
}

// ZyrionOr applies strong Kleene disjunction. True is decisive;
// otherwise an indeterminate operand keeps the result indeterminate.
func ZyrionOr(left, right ZyrionValue) (ZyrionValue, error) {
	if !left.Valid() {
		return ZyrionIndeterminate, fmt.Errorf("per: invalid left Zyrion operand %d", left)
	}
	if !right.Valid() {
		return ZyrionIndeterminate, fmt.Errorf("per: invalid right Zyrion operand %d", right)
	}
	if left == ZyrionTrue || right == ZyrionTrue {
		return ZyrionTrue, nil
	}
	if left == ZyrionFalse && right == ZyrionFalse {
		return ZyrionFalse, nil
	}
	return ZyrionIndeterminate, nil
}
