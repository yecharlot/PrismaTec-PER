package per

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func mustLispForm(t *testing.T, source string) LispValue {
	t.Helper()
	value, err := ParseLispValue(source, LispParseOptions{})
	if err != nil {
		t.Fatalf("ParseLispValue(%q): %v", source, err)
	}
	return value
}

func TestLispEvaluatorOriginalCoreForms(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want string
	}{
		{"igual true", "(igual 7 7)", "si"},
		{"igual false", "(igual 7 8)", "no"},
		{"arithmetic", "(+ 2 3 4)", "9"},
		{"string", "(str \"PER\" \"-\" 2)", "\"PER-2\""},
		{"conditional true", "(si (igual 2 2) (+ 1 2))", "3"},
		{"conditional false", "(si (igual 2 3) (+ 1 2))", "no"},
		{"sequence", "(secuencia (def x 4) (set! x (+ x 3)) x)", "7"},
		{"progn alias", "(progn (def x 1) (set! x 5) x)", "5"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			env := NewLispEnvironment(nil)
			got, err := EvaluateLisp(context.Background(), mustLispForm(t, test.src), env, LispEvalOptions{})
			if err != nil {
				t.Fatal(err)
			}
			formatted, err := FormatLispValue(got.Value)
			if err != nil {
				t.Fatal(err)
			}
			if formatted != test.want {
				t.Fatalf("value=%s, want %s", formatted, test.want)
			}
			if len(got.Proposals) != 0 {
				t.Fatalf("unexpected proposals: %#v", got.Proposals)
			}
		})
	}
}

func TestLispEvaluatorLexicalEnvironment(t *testing.T) {
	parent := NewLispEnvironment(nil)
	if err := parent.Define("outer", NewLispInteger(10)); err != nil {
		t.Fatal(err)
	}
	child := NewLispEnvironment(parent)
	if err := child.Define("inner", NewLispInteger(2)); err != nil {
		t.Fatal(err)
	}
	if _, err := EvaluateLisp(context.Background(), mustLispForm(t, "(set! outer (+ outer inner))"), child, LispEvalOptions{}); err != nil {
		t.Fatal(err)
	}
	got, ok := parent.Lookup("outer")
	if !ok || got.(LispInteger).Value() != 12 {
		t.Fatalf("outer binding=%#v, want 12", got)
	}
	if _, ok := parent.Lookup("inner"); ok {
		t.Fatal("child binding leaked into parent")
	}
}

func TestLispEvaluatorMemoryFormsOnlyProduceProposals(t *testing.T) {
	memory := map[string]string{"stock": "10"}
	form := mustLispForm(t, "(secuencia (recordar stock (+ 10 5)) (borrar obsolete) (leer stock))")
	got, err := EvaluateLisp(context.Background(), form, NewLispEnvironment(nil), LispEvalOptions{Memory: memory})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Proposals) != 2 {
		t.Fatalf("proposals=%#v, want remember and delete", got.Proposals)
	}
	want := []LispProposal{
		{Kind: LispProposalRemember, Key: "stock", Value: "15"},
		{Kind: LispProposalDelete, Key: "obsolete"},
	}
	if !reflect.DeepEqual(got.Proposals, want) {
		t.Fatalf("proposals=%#v, want %#v", got.Proposals, want)
	}
	if memory["stock"] != "10" {
		t.Fatalf("evaluation mutated caller memory: %#v", memory)
	}
	formatted, err := FormatLispValue(got.Value)
	if err != nil {
		t.Fatal(err)
	}
	if formatted != "15" {
		t.Fatalf("leer result=%#v (formatted %q), want staged read-your-writes value 15", got.Value, formatted)
	}
}

func TestLispEvaluatorDoesNotEvaluateUnselectedBranch(t *testing.T) {
	form := mustLispForm(t, "(si (igual 1 1) 9 (recordar forbidden 1))")
	got, err := EvaluateLisp(context.Background(), form, NewLispEnvironment(nil), LispEvalOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Proposals) != 0 {
		t.Fatalf("unselected branch produced proposals: %#v", got.Proposals)
	}
	if got.Value.(LispInteger).Value() != 9 {
		t.Fatalf("value=%#v, want 9", got.Value)
	}
}

func TestLispEvaluatorBudgetsAndCancellation(t *testing.T) {
	form := mustLispForm(t, "(+ (+ 1 2) 3)")
	if _, err := EvaluateLisp(context.Background(), form, NewLispEnvironment(nil), LispEvalOptions{MaxSteps: 2}); err == nil {
		t.Fatal("step budget was not enforced")
	}
	if _, err := EvaluateLisp(context.Background(), form, NewLispEnvironment(nil), LispEvalOptions{MaxDepth: 1}); err == nil {
		t.Fatal("depth budget was not enforced")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := EvaluateLisp(ctx, form, NewLispEnvironment(nil), LispEvalOptions{}); err == nil {
		t.Fatal("cancellation was not enforced")
	}
}

func TestLispEvaluatorRejectsUnknownAndUnboundForms(t *testing.T) {
	for _, source := range []string{"missing", "(unknown 1)", "(set! missing 2)", "(+ 1 \"two\")"} {
		if _, err := EvaluateLisp(context.Background(), mustLispForm(t, source), NewLispEnvironment(nil), LispEvalOptions{}); err == nil {
			t.Errorf("EvaluateLisp(%q) unexpectedly succeeded", source)
		}
	}
}

func TestLispEvaluatorConditionUnknownDoesNotAuthorizeEitherBranch(t *testing.T) {
	for _, source := range []string{
		"(si incierto (recordar selected 1))",
		"(si incierto (recordar selected 1) (recordar fallback 2))",
		"(si 2 (recordar selected 1))",
		"(si 2 (recordar selected 1) (recordar fallback 2))",
	} {
		t.Run(source, func(t *testing.T) {
			got, err := EvaluateLisp(context.Background(), mustLispForm(t, source), NewLispEnvironment(nil), LispEvalOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Proposals) != 0 {
				t.Fatalf("indeterminate condition produced branch proposal: %#v", got.Proposals)
			}
			formatted, err := FormatLispValue(got.Value)
			if err != nil {
				t.Fatal(err)
			}
			want := "incierto"
			if strings.Contains(source, "(si 2 ") {
				want = "2"
			}
			if formatted != want {
				t.Fatalf("indeterminate result=%q, want %s", formatted, want)
			}
		})
	}
}

func TestLispEvaluatorRememberPreflightAccountsForEscapedControlBytes(t *testing.T) {
	op, err := NewLispSymbol("recordar")
	if err != nil {
		t.Fatal(err)
	}
	key, err := NewLispSymbol("control")
	if err != nil {
		t.Fatal(err)
	}
	value := NewLispString(strings.Repeat("\x00", 8))
	form, err := NewLispList(op, key, value)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := FormatLispValue(value)
	if err != nil {
		t.Fatal(err)
	}
	exactBudget := len("control") + 1 + len(canonical)

	// The old two-bytes-per-input-byte estimate admitted this budget even
	// though strconv.Quote needs four bytes per NUL escape.
	if _, err := EvaluateLisp(
		context.Background(), form, NewLispEnvironment(nil),
		LispEvalOptions{MaxProposalBytes: len("control") + 1 + 2*len(value.Value()) + 2},
	); err == nil {
		t.Fatal("escaped control bytes passed a proposal budget smaller than their canonical encoding")
	}

	got, err := EvaluateLisp(
		context.Background(), form, NewLispEnvironment(nil),
		LispEvalOptions{MaxProposalBytes: exactBudget},
	)
	if err != nil {
		t.Fatalf("exact canonical proposal budget was rejected: %v", err)
	}
	if len(got.Proposals) != 1 || got.Proposals[0].Value != canonical {
		t.Fatalf("proposal=%#v, want canonical value %q", got.Proposals, canonical)
	}
}

func TestLispEvaluatorCumulativeProposalByteBudget(t *testing.T) {
	form := mustLispForm(t, "(secuencia (recordar first \"12345678\") (recordar second \"12345678\"))")
	got, err := EvaluateLisp(context.Background(), form, NewLispEnvironment(nil), LispEvalOptions{MaxProposalBytes: 49})
	if err != nil {
		t.Fatalf("proposal set below budget was rejected: %v", err)
	}
	if len(got.Proposals) != 2 {
		t.Fatalf("proposals=%d, want 2", len(got.Proposals))
	}
	if _, err := EvaluateLisp(context.Background(), form, NewLispEnvironment(nil), LispEvalOptions{MaxProposalBytes: 32}); err == nil {
		t.Fatal("cumulative proposal bytes exceeded the configured budget without an error")
	}
}

func TestLispEvaluatorRememberLeerCanonicalRoundTrip(t *testing.T) {
	for _, source := range []string{`(recordar greeting "hola PER")`, `(recordar count 42)`} {
		t.Run(source, func(t *testing.T) {
			written, err := EvaluateLisp(context.Background(), mustLispForm(t, source), NewLispEnvironment(nil), LispEvalOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if len(written.Proposals) != 1 || written.Proposals[0].Kind != LispProposalRemember {
				t.Fatalf("remember proposals=%#v", written.Proposals)
			}
			key := written.Proposals[0].Key
			committed := map[string]string{key: written.Proposals[0].Value}
			read, err := EvaluateLisp(context.Background(), mustLispForm(t, "(leer "+key+")"), NewLispEnvironment(nil), LispEvalOptions{Memory: committed})
			if err != nil {
				t.Fatal(err)
			}
			got, err := FormatLispValue(read.Value)
			if err != nil {
				t.Fatal(err)
			}
			if got != written.Proposals[0].Value {
				t.Fatalf("round-trip=%q, want canonical %q", got, written.Proposals[0].Value)
			}
		})
	}
}

func TestLispEvaluatorLeerDecodesNestedCanonicalValue(t *testing.T) {
	const canonical = `(alpha "beta" 3)`
	read, err := EvaluateLisp(
		context.Background(),
		mustLispForm(t, "(leer nested)"),
		NewLispEnvironment(nil),
		LispEvalOptions{Memory: map[string]string{"nested": canonical}},
	)
	if err != nil {
		t.Fatal(err)
	}
	got, err := FormatLispValue(read.Value)
	if err != nil {
		t.Fatal(err)
	}
	if got != canonical {
		t.Fatalf("nested canonical value=%q, want %q", got, canonical)
	}
}

func TestLispEvaluatorLeerAcceptsStoredStringWithinProposalBudget(t *testing.T) {
	const size = 70 << 10
	canonical := "\"" + strings.Repeat("x", size) + "\""
	read, err := EvaluateLisp(
		context.Background(),
		mustLispForm(t, "(leer large)"),
		NewLispEnvironment(nil),
		LispEvalOptions{
			MaxStringBytes:   size,
			MaxProposalBytes: 128 << 10,
			Memory:           map[string]string{"large": canonical},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	value, ok := read.Value.(LispString)
	if !ok {
		t.Fatalf("leer returned %T, want LispString", read.Value)
	}
	if len(value.Value()) != size {
		t.Fatalf("leer string length=%d, want %d", len(value.Value()), size)
	}
}

func TestLispEvaluatorLeerCachesDecodedValuesAndBudgetsUniqueBytes(t *testing.T) {
	const canonical = `(alpha "beta" 3)`
	form := mustLispForm(t, "(secuencia (leer shared) (leer shared))")
	got, err := EvaluateLisp(
		context.Background(),
		form,
		NewLispEnvironment(nil),
		LispEvalOptions{
			MaxProposalBytes: len(canonical),
			Memory:           map[string]string{"shared": canonical},
		},
	)
	if err != nil {
		t.Fatalf("repeated read exceeded unique-byte budget: %v", err)
	}
	formatted, err := FormatLispValue(got.Value)
	if err != nil {
		t.Fatal(err)
	}
	if formatted != canonical {
		t.Fatalf("repeated read=%q, want %q", formatted, canonical)
	}

	_, err = EvaluateLisp(
		context.Background(),
		mustLispForm(t, "(secuencia (leer first) (leer second))"),
		NewLispEnvironment(nil),
		LispEvalOptions{
			MaxProposalBytes: len(canonical),
			Memory: map[string]string{
				"first":  canonical,
				"second": canonical,
			},
		},
	)
	if err == nil {
		t.Fatal("distinct decoded values exceeded the cumulative read budget without an error")
	}
}

func TestLispEvaluatorLeerRejectsCorruptCanonicalMemory(t *testing.T) {
	_, err := EvaluateLisp(context.Background(), mustLispForm(t, "(leer broken)"), NewLispEnvironment(nil), LispEvalOptions{Memory: map[string]string{"broken": "\"unterminated"}})
	if err == nil {
		t.Fatal("leer accepted corrupt canonical memory")
	}
}

func TestLispEvaluatorStringByteBudget(t *testing.T) {
	form := mustLispForm(t, `(secuencia (def x "1234") (set! x (str x x)))`)
	_, err := EvaluateLisp(context.Background(), form, NewLispEnvironment(nil), LispEvalOptions{MaxStringBytes: 7})
	if err == nil {
		t.Fatal("string doubling exceeded the byte budget without an error")
	}
}

func TestLispEvaluatorStringByteBudgetAllowsExactLimit(t *testing.T) {
	form := mustLispForm(t, `(str "123" "4567")`)
	got, err := EvaluateLisp(context.Background(), form, NewLispEnvironment(nil), LispEvalOptions{MaxStringBytes: 7})
	if err != nil {
		t.Fatal(err)
	}
	if got.Value.(LispString).Value() != "1234567" {
		t.Fatalf("string=%q, want exact seven-byte result", got.Value.(LispString).Value())
	}
}

func TestLispAIQuoteAndReaderShorthandPreserveCodeAsData(t *testing.T) {
	for _, source := range []string{
		"(quote (+ 1 2))",
		"'(+ 1 2)",
		"'(recordar protected 99)",
	} {
		t.Run(source, func(t *testing.T) {
			got, err := EvaluateLisp(context.Background(), mustLispForm(t, source), NewLispEnvironment(nil), LispEvalOptions{})
			if err != nil {
				t.Fatal(err)
			}
			formatted, err := FormatLispValue(got.Value)
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Proposals) != 0 {
				t.Fatalf("quoted code produced effects: %#v", got.Proposals)
			}
			if !strings.HasPrefix(formatted, "(+") && source != "'(recordar protected 99)" {
				t.Fatalf("quoted form was evaluated or changed: %s", formatted)
			}
			if source == "'(recordar protected 99)" && formatted != "(recordar protected 99)" {
				t.Fatalf("quoted effect form=%s", formatted)
			}
		})
	}
}

func TestLispAISymbolicListTransformations(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{"(list 'alpha 2 \"three\")", "(alpha 2 \"three\")"},
		{"(cons 'alpha '(beta gamma))", "(alpha beta gamma)"},
		{"(car '(alpha beta))", "alpha"},
		{"(cdr '(alpha beta))", "(beta)"},
		{"(append '(alpha beta) '(gamma) nil)", "(alpha beta gamma)"},
		{"(length '(alpha beta gamma))", "3"},
		{"(symbol? 'alpha)", "si"},
		{"(atom? '(alpha))", "no"},
		{"(equal? '(alpha 2) '(alpha 2))", "si"},
		{"(subst 'omega 'beta '(alpha beta (beta gamma)))", "(alpha omega (omega gamma))"},
	}
	for _, test := range tests {
		t.Run(test.source, func(t *testing.T) {
			got, err := EvaluateLisp(context.Background(), mustLispForm(t, test.source), NewLispEnvironment(nil), LispEvalOptions{})
			if err != nil {
				t.Fatal(err)
			}
			formatted, err := FormatLispValue(got.Value)
			if err != nil {
				t.Fatal(err)
			}
			if formatted != test.want {
				t.Fatalf("value=%s, want %s", formatted, test.want)
			}
			if len(got.Proposals) != 0 {
				t.Fatalf("pure symbolic transform emitted proposals: %#v", got.Proposals)
			}
		})
	}
}

func TestLispAISymbolicTransformationsRespectEvaluationAndBudgets(t *testing.T) {
	got, err := EvaluateLisp(
		context.Background(),
		mustLispForm(t, "(si (equal? '(a b) '(a b)) (car '(ready)) (recordar forbidden 1))"),
		NewLispEnvironment(nil),
		LispEvalOptions{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Proposals) != 0 || got.Value.(LispSymbol).Name() != "ready" {
		t.Fatalf("symbolic condition result=%#v proposals=%#v", got.Value, got.Proposals)
	}

	if _, err := EvaluateLisp(
		context.Background(),
		mustLispForm(t, "(subst 'x 'a '(a (a a)))"),
		NewLispEnvironment(nil),
		LispEvalOptions{MaxSteps: 8},
	); err == nil {
		t.Fatal("subst traversal escaped the evaluator step budget")
	}
	for _, source := range []string{
		"(cons 'a 2)",
		"(car 2)",
		"(append '(a) 2)",
		"(length 'a)",
		"(subst 'a 'b)",
	} {
		if _, err := EvaluateLisp(context.Background(), mustLispForm(t, source), NewLispEnvironment(nil), LispEvalOptions{}); err == nil {
			t.Errorf("invalid symbolic form %q unexpectedly succeeded", source)
		}
	}
}

func TestLispAISymbolicDataOutputBudget(t *testing.T) {
	for _, source := range []string{
		"'(alpha beta gamma)",
		"(append '(alpha beta) '(gamma delta))",
		"(subst 'replacement 'a '(a a a))",
	} {
		if _, err := EvaluateLisp(
			context.Background(),
			mustLispForm(t, source),
			NewLispEnvironment(nil),
			LispEvalOptions{MaxStringBytes: 8},
		); err == nil {
			t.Errorf("symbolic output budget accepted oversized form %q", source)
		}
	}
}

func TestLispEvaluatorUsesOnlyClosedZyrionIntegerConditions(t *testing.T) {
	tests := []struct {
		source string
		want   string
	}{
		{source: "(si 1 7 8)", want: "7"},
		{source: "(si 0 7 8)", want: "8"},
		{source: "(si 2 7 8)", want: "2"},
	}
	for _, test := range tests {
		got, err := EvaluateLisp(context.Background(), mustLispForm(t, test.source), NewLispEnvironment(nil), LispEvalOptions{})
		if err != nil {
			t.Fatalf("EvaluateLisp(%q): %v", test.source, err)
		}
		formatted, err := FormatLispValue(got.Value)
		if err != nil {
			t.Fatal(err)
		}
		if formatted != test.want {
			t.Fatalf("EvaluateLisp(%q)=%q, want %q", test.source, formatted, test.want)
		}
	}
	for _, source := range []string{"(si 3 7 8)", "(si -1 7 8)"} {
		if _, err := EvaluateLisp(context.Background(), mustLispForm(t, source), NewLispEnvironment(nil), LispEvalOptions{}); err == nil {
			t.Errorf("EvaluateLisp(%q) accepted a value outside Zyrion's 0/1/2 domain", source)
		}
	}
}


func TestLispEvaluatorAlsetStateFormsUseOrderedStagedOverlay(t *testing.T) {
	memory := map[string]string{"counter": "4", "drawerOpen": "false"}
	source := `(secuencia
		(set-state "counter" 0)
		(incf-state "counter")
		(incf-state "counter" 5)
		(toggle-state "drawerOpen")
		(when-state "route" "detail" (set-state "visited" true))
		(get-state "counter"))`
	got, err := EvaluateLisp(context.Background(), mustLispForm(t, source), NewLispEnvironment(nil), LispEvalOptions{Memory: memory})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Proposals) != 4 {
		t.Fatalf("ordered state proposals=%#v, want 4", got.Proposals)
	}
	want := []LispProposal{
		{Kind: LispProposalRemember, Key: "counter", Value: "0"},
		{Kind: LispProposalRemember, Key: "counter", Value: "1"},
		{Kind: LispProposalRemember, Key: "counter", Value: "6"},
		{Kind: LispProposalRemember, Key: "drawerOpen", Value: "true"},
	}
	if !reflect.DeepEqual(got.Proposals, want) {
		t.Fatalf("proposals=%#v, want %#v", got.Proposals, want)
	}
	value, err := FormatLispValue(got.Value)
	if err != nil {
		t.Fatal(err)
	}
	if value != "6" {
		t.Fatalf("read-your-writes result=%s, want 6", value)
	}
	if memory["counter"] != "4" || memory["drawerOpen"] != "false" {
		t.Fatalf("evaluation mutated committed snapshot: %#v", memory)
	}
}

func TestLispEvaluatorWhenStateAndStatesAreDeterministic(t *testing.T) {
	source := `(secuencia
		(set-state "route" "detail")
		(when-state "route" "detail" (set-state "visited" true))
		(states))`
	got, err := EvaluateLisp(context.Background(), mustLispForm(t, source), NewLispEnvironment(nil), LispEvalOptions{
		Memory: map[string]string{"obsolete": "7"},
	})
	if err != nil {
		t.Fatal(err)
	}
	formatted, err := FormatLispValue(got.Value)
	if err != nil {
		t.Fatal(err)
	}
	want := `(("obsolete" 7) ("route" "detail") ("visited" true))`
	if formatted != want {
		t.Fatalf("states=%s, want %s", formatted, want)
	}
	if len(got.Proposals) != 2 {
		t.Fatalf("when-state proposals=%#v, want set-state and visited", got.Proposals)
	}
}

func TestLispEvaluatorToggleStateRejectsNonBooleanAndStateArithmeticOverflow(t *testing.T) {
	for _, test := range []struct {
		source string
		memory map[string]string
	}{
		{source: `(toggle-state "name")`, memory: map[string]string{"name": `"Esteban"`}},
		{source: `(incf-state "counter")`, memory: map[string]string{"counter": "9223372036854775807"}},
		{source: `(incf-state "counter" -1)`, memory: map[string]string{"counter": "-9223372036854775808"}},
	} {
		if _, err := EvaluateLisp(context.Background(), mustLispForm(t, test.source), NewLispEnvironment(nil), LispEvalOptions{Memory: test.memory}); err == nil {
			t.Errorf("EvaluateLisp(%q) unexpectedly succeeded", test.source)
		}
	}
}


func TestLispEvaluatorToggleNilAndStatesOutputBudget(t *testing.T) {
	toggled, err := EvaluateLisp(
		context.Background(),
		mustLispForm(t, `(toggle-state "open")`),
		NewLispEnvironment(nil),
		LispEvalOptions{Memory: map[string]string{"open": "nil"}},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(toggled.Proposals) != 1 || toggled.Proposals[0].Value != "true" {
		t.Fatalf("nil toggle proposals=%#v, want true", toggled.Proposals)
	}

	_, err = EvaluateLisp(
		context.Background(),
		mustLispForm(t, "(states)"),
		NewLispEnvironment(nil),
		LispEvalOptions{
			MaxStringBytes: 8,
			Memory: map[string]string{
				"first":  `"123456"`,
				"second": `"abcdef"`,
			},
		},
	)
	if err == nil {
		t.Fatal("states escaped the symbolic output byte budget")
	}
}
