package per

import (
	"context"
	"errors"
	"testing"
)

func TestLispAIProducesTransitionPlanWithoutMutatingSnapshot(t *testing.T) {
	program, err := CompileLispAI(`(begin (define current (get "status")) (if (equal? current "ready") (propose-set "status" "running") (propose-set "status" "waiting")))`)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := Snapshot{Version: 4, values: map[string]string{"status": "ready"}}
	result, err := program.Evaluate(context.Background(), snapshot, LispLimits{MaxSteps: 100, MaxDepth: 32})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.values["status"] != "ready" {
		t.Fatalf("evaluation mutated source snapshot: %#v", snapshot.values)
	}
	if len(result.Mutations) != 1 || result.Mutations[0].Key != "status" || result.Mutations[0].Value != "running" {
		t.Fatalf("unexpected transition plan: %#v", result.Mutations)
	}
}

func TestLispAIQuotedCodeCanBeEvaluatedAsData(t *testing.T) {
	program, err := CompileLispAI(`(eval (quote (propose-set "mode" "symbolically-built")))`)
	if err != nil {
		t.Fatal(err)
	}
	result, err := program.Evaluate(context.Background(), Snapshot{}, LispLimits{MaxSteps: 100, MaxDepth: 32})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Mutations) != 1 || result.Mutations[0].Value != "symbolically-built" {
		t.Fatalf("quoted program did not produce mutation plan: %#v", result)
	}
}

func TestLispAIDefineLambdaAndApply(t *testing.T) {
	program, err := CompileLispAI(`(begin (define make-value (lambda (x) (propose-set "generated" x))) (apply make-value (list "from-lambda")))`)
	if err != nil {
		t.Fatal(err)
	}
	result, err := program.Evaluate(context.Background(), Snapshot{}, LispLimits{MaxSteps: 100, MaxDepth: 32})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Mutations) != 1 || result.Mutations[0].Value != "from-lambda" {
		t.Fatalf("lambda did not produce plan: %#v", result.Mutations)
	}
}

func TestLispAIRejectsUnresolvedZyrionBranch(t *testing.T) {
	program, err := CompileLispAI(`(if condition "yes" "no")`)
	if err != nil {
		t.Fatal(err)
	}
	evaluation := &lispEvaluation{
		ctx: context.Background(),
		snapshot: map[string]string{},
		limits: LispLimits{MaxSteps: 20, MaxDepth: 10},
		env: &lispEnvironment{values: map[string]any{"condition": ZyrionIndeterminate}},
	}
	_, err = evaluation.evaluate(program.root, 0)
	if !errors.Is(err, ErrLispIndeterminateCondition) {
		t.Fatalf("error = %v, want unresolved Zyrion condition", err)
	}
}

func TestLispAIEnforcesEvaluationLimits(t *testing.T) {
	program, err := CompileLispAI(`(begin "a" "b" "c")`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = program.Evaluate(context.Background(), Snapshot{}, LispLimits{MaxSteps: 2, MaxDepth: 10})
	if !errors.Is(err, ErrLispStepLimit) {
		t.Fatalf("error = %v, want step limit", err)
	}
}

func TestLispAIRejectsMalformedAndUnboundPrograms(t *testing.T) {
	if _, err := CompileLispAI(`(begin "unclosed"`); !errors.Is(err, ErrLispSyntax) {
		t.Fatalf("malformed syntax error = %v", err)
	}
	program, err := CompileLispAI(`(missing "value")`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := program.Evaluate(context.Background(), Snapshot{}, LispLimits{MaxSteps: 20, MaxDepth: 10}); !errors.Is(err, ErrLispEvaluation) {
		t.Fatalf("unbound form error = %v", err)
	}
}

func TestLispAIPlanOnlyTakesEffectThroughRequestTransition(t *testing.T) {
	program, err := CompileLispAI(`(propose-set "status" "changed")`)
	if err != nil {
		t.Fatal(err)
	}
	result, err := program.Evaluate(context.Background(), Snapshot{Version: 0, values: map[string]string{"status": "before"}}, LispLimits{MaxSteps: 20, MaxDepth: 10})
	if err != nil {
		t.Fatal(err)
	}
	entity, err := NewEntity(Config{
		Identity: Identity{RootCID: "root:lisp-plan", NodeID: "node:lisp-plan", PeerID: "peer:lisp-plan"},
		Authority: NewAuthority("owner", map[string][]string{"owner": {"lisp.execute"}}),
		Initial: map[string]string{"status": "before"},
		Authenticator: allowAllAuthenticator{},
		Persister: discardPersister{},
		Replicator: discardReplicator{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(context.Background(), TransitionRequest{
		ID: "lisp-plan-1", ActorID: "owner", Capability: "lisp.execute",
		ExpectedVersion: 0, Operation: result.Operation(),
	}); err != nil {
		t.Fatal(err)
	}
	if got, _ := entity.Snapshot().Value("status"); got != "changed" {
		t.Fatalf("committed value = %q, want changed", got)
	}
}
