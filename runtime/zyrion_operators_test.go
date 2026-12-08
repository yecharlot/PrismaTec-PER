package per

import "testing"

func TestZyrionNotTruthTable(t *testing.T) {
	tests := []struct{ in, want ZyrionValue }{
		{ZyrionFalse, ZyrionTrue},
		{ZyrionTrue, ZyrionFalse},
		{ZyrionIndeterminate, ZyrionIndeterminate},
	}
	for _, test := range tests {
		got, err := ZyrionNot(test.in)
		if err != nil || got != test.want {
			t.Errorf("NOT(%d)=(%d,%v), want %d", test.in, got, err, test.want)
		}
	}
}

func TestZyrionBinaryTruthTables(t *testing.T) {
	and := [][]ZyrionValue{
		{ZyrionFalse, ZyrionFalse, ZyrionFalse},
		{ZyrionFalse, ZyrionTrue, ZyrionIndeterminate},
		{ZyrionFalse, ZyrionIndeterminate, ZyrionIndeterminate},
	}
	or := [][]ZyrionValue{
		{ZyrionFalse, ZyrionTrue, ZyrionIndeterminate},
		{ZyrionTrue, ZyrionTrue, ZyrionTrue},
		{ZyrionIndeterminate, ZyrionTrue, ZyrionIndeterminate},
	}
	values := []ZyrionValue{ZyrionFalse, ZyrionTrue, ZyrionIndeterminate}
	for i, left := range values {
		for j, right := range values {
			gotAnd, errAnd := ZyrionAnd(left, right)
			if errAnd != nil || gotAnd != and[i][j] {
				t.Errorf("AND(%d,%d)=(%d,%v), want %d", left, right, gotAnd, errAnd, and[i][j])
			}
			gotOr, errOr := ZyrionOr(left, right)
			if errOr != nil || gotOr != or[i][j] {
				t.Errorf("OR(%d,%d)=(%d,%v), want %d", left, right, gotOr, errOr, or[i][j])
			}
		}
	}
}

func TestZyrionOperatorsRejectInvalidValues(t *testing.T) {
	if _, err := ZyrionNot(ZyrionValue(3)); err == nil {
		t.Fatal("NOT accepted invalid operand")
	}
	if _, err := ZyrionAnd(ZyrionTrue, ZyrionValue(3)); err == nil {
		t.Fatal("AND accepted invalid operand")
	}
	if _, err := ZyrionOr(ZyrionValue(3), ZyrionFalse); err == nil {
		t.Fatal("OR accepted invalid operand")
	}
}
