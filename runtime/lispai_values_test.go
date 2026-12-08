package per

import (
	"reflect"
	"testing"
)

func TestLispAIValuesHaveCanonicalRepresentations(t *testing.T) {
	symbol, err := NewLispSymbol("inventory-item")
	if err != nil {
		t.Fatal(err)
	}
	list, err := NewLispList(symbol, NewLispInteger(42), NewLispString("shelf A"), LispNil{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := FormatLispValue(list)
	if err != nil {
		t.Fatal(err)
	}
	want := "(inventory-item 42 \"shelf A\" nil)"
	if got != want {
		t.Fatalf("FormatLispValue()=%q, want %q", got, want)
	}
}

func TestLispAISymbolRejectsReaderDelimiters(t *testing.T) {
	for _, name := range []string{"", "two words", "(call)", "quoted\"name", "a;b", "nil", "42", "-42"} {
		if _, err := NewLispSymbol(name); err == nil {
			t.Errorf("NewLispSymbol(%q) unexpectedly succeeded", name)
		}
	}
}

func TestLispAIListDefensivelyCopiesElements(t *testing.T) {
	first, _ := NewLispSymbol("first")
	second, _ := NewLispSymbol("second")
	input := []LispValue{first}
	list, err := NewLispList(input...)
	if err != nil {
		t.Fatal(err)
	}
	input[0] = second
	got := list.Elements()
	if !reflect.DeepEqual(got[0], first) {
		t.Fatalf("constructor retained caller slice: got %#v", got[0])
	}
	got[0] = second
	again := list.Elements()
	if !reflect.DeepEqual(again[0], first) {
		t.Fatalf("Elements exposed backing slice: got %#v", again[0])
	}
}

func TestLispAIRejectsNilListElementsAndUnsupportedValues(t *testing.T) {
	if _, err := NewLispList(nil); err == nil {
		t.Fatal("NewLispList accepted nil element")
	}
	if _, err := FormatLispValue(nil); err == nil {
		t.Fatal("FormatLispValue accepted nil")
	}
	if _, err := FormatLispValue(LispSymbol{}); err == nil {
		t.Fatal("FormatLispValue accepted zero-value symbol")
	}
}
