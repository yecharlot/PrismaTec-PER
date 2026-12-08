package per

import (
	"reflect"
	"testing"
)

func TestLispAIParserPrinterRoundTrip(t *testing.T) {
	source := "(define inventory (item 42 \"shelf\\nA\" nil))"
	value, err := ParseLispValue(source, LispParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	formatted, err := FormatLispValue(value)
	if err != nil {
		t.Fatal(err)
	}
	if formatted != source {
		t.Fatalf("round trip=%q, want %q", formatted, source)
	}
	again, err := ParseLispValue(formatted, LispParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(value, again) {
		t.Fatalf("parse/print changed form: %#v != %#v", value, again)
	}
}

func TestLispAIParserCommentsAndAtoms(t *testing.T) {
	value, err := ParseLispValue("; heading\n(alpha 0 -12 \"text\" nil) ; tail", LispParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := FormatLispValue(value)
	if err != nil {
		t.Fatal(err)
	}
	if got != "(alpha 0 -12 \"text\" nil)" {
		t.Fatalf("got %q", got)
	}
}

func TestLispAIParserRejectsMalformedInput(t *testing.T) {
	for _, source := range []string{")", "(", "(a", "\"unterminated", "(a))", "a b", "9223372036854775808"} {
		if _, err := ParseLispValue(source, LispParseOptions{}); err == nil {
			t.Errorf("ParseLispValue(%q) unexpectedly succeeded", source)
		}
	}
}

func TestLispAIParserEnforcesResourceLimits(t *testing.T) {
	tests := []struct {
		name string
		src  string
		opts LispParseOptions
	}{
		{"input", "abcdef", LispParseOptions{MaxInputBytes: 3}},
		{"depth", "(((a)))", LispParseOptions{MaxDepth: 2}},
		{"tokens", "(a b c)", LispParseOptions{MaxTokens: 3}},
		{"token", "abcdef", LispParseOptions{MaxTokenBytes: 3}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := ParseLispValue(test.src, test.opts); err == nil {
				t.Fatalf("expected %s limit error", test.name)
			}
		})
	}
}

func TestLispAIParserRejectsInvalidUTF8(t *testing.T) {
	if _, err := ParseLispValue(string([]byte{0xff}), LispParseOptions{}); err == nil {
		t.Fatal("invalid UTF-8 accepted")
	}
}


func TestLispAIQuoteReaderShorthandCanonicalizesToExplicitForm(t *testing.T) {
	for _, test := range []struct {
		source string
		want   string
	}{
		{"'alpha", "(quote alpha)"},
		{"'(alpha beta)", "(quote (alpha beta))"},
		{"'(+ 1 (beta))", "(quote (+ 1 (beta)))"},
	} {
		value, err := ParseLispValue(test.source, LispParseOptions{})
		if err != nil {
			t.Fatalf("ParseLispValue(%q): %v", test.source, err)
		}
		formatted, err := FormatLispValue(value)
		if err != nil {
			t.Fatal(err)
		}
		if formatted != test.want {
			t.Fatalf("canonical quote=%q, want %q", formatted, test.want)
		}
		again, err := ParseLispValue(formatted, LispParseOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(value, again) {
			t.Fatalf("quote round-trip changed value: %#v != %#v", value, again)
		}
	}
}

func TestLispAIQuoteReaderRejectsMissingForm(t *testing.T) {
	if _, err := ParseLispValue("'", LispParseOptions{}); err == nil {
		t.Fatal("quote reader accepted a missing form")
	}
}
