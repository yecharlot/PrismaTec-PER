package per

import (
	"context"
	"errors"
	"testing"
)

func TestLispMemoryOperationCommitsOnlyThroughRequestTransition(t *testing.T) {
	fixture := newTestFixture(t, map[string]string{
		"stock": "10",
		"obsolete": "remove-me",
	})
	snapshot := fixture.entity.Snapshot()
	form, err := ParseLispValue("(secuencia (recordar stock (+ 10 5)) (borrar obsolete))", LispParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	evaluation, err := EvaluateLisp(context.Background(), form, NewLispEnvironment(nil), LispEvalOptions{Memory: snapshot.Data()})
	if err != nil {
		t.Fatal(err)
	}
	operation, err := NewLispMemoryOperation(evaluation)
	if err != nil {
		t.Fatal(err)
	}

	// Preparation/evaluation cannot mutate committed entity memory.
	if got, _ := fixture.entity.Snapshot().Value("stock"); got != "10" {
		t.Fatalf("pre-commit stock=%q, want 10", got)
	}
	if _, exists := fixture.entity.Snapshot().Value("obsolete"); !exists {
		t.Fatal("pre-commit evaluation deleted committed memory")
	}

	if _, err := fixture.entity.RequestTransition(context.Background(), validRequest("lisp-memory-1", snapshot.Version, operation)); err != nil {
		t.Fatal(err)
	}
	committed := fixture.entity.Snapshot()
	if got, _ := committed.Value("stock"); got != "15" {
		t.Fatalf("committed stock=%q, want 15", got)
	}
	if _, exists := committed.Value("obsolete"); exists {
		t.Fatal("committed delete proposal did not remove obsolete key")
	}
	if committed.Version != 1 || len(fixture.store.snapshot()) != 1 {
		t.Fatalf("version=%d persisted records=%d, want 1/1", committed.Version, len(fixture.store.snapshot()))
	}
}

func TestLispMemoryOperationRequiresAuthorityAndPreservesStateOnFailure(t *testing.T) {
	fixture := newTestFixture(t, map[string]string{"stock": "10"})
	evaluation := LispEvaluation{Proposals: []LispProposal{{Kind: LispProposalRemember, Key: "stock", Value: "20"}}}
	operation, err := NewLispMemoryOperation(evaluation)
	if err != nil {
		t.Fatal(err)
	}
	request := validRequest("lisp-memory-denied", 0, operation)
	request.Capability = "admin"
	if _, err := fixture.entity.RequestTransition(context.Background(), request); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("unauthorized transition error=%v, want ErrUnauthorized", err)
	}
	if got, _ := fixture.entity.Snapshot().Value("stock"); got != "10" {
		t.Fatalf("unauthorized transition changed stock to %q", got)
	}

	fixture.store.err = errors.New("storage unavailable")
	request = validRequest("lisp-memory-storage-failure", 0, operation)
	if _, err := fixture.entity.RequestTransition(context.Background(), request); err == nil {
		t.Fatal("storage failure unexpectedly committed LISPAI memory")
	}
	if got, _ := fixture.entity.Snapshot().Value("stock"); got != "10" {
		t.Fatalf("failed persistence changed stock to %q", got)
	}
	if fixture.entity.Snapshot().Version != 0 {
		t.Fatalf("failed persistence advanced version to %d", fixture.entity.Snapshot().Version)
	}
}

func TestNewLispMemoryOperationRejectsForgedOrNonCanonicalProposals(t *testing.T) {
	tests := []struct {
		name string
		proposal LispProposal
	}{
		{"empty key", LispProposal{Kind: LispProposalRemember, Value: "1"}},
		{"unknown kind", LispProposal{Kind: 99, Key: "x"}},
		{"delete with value", LispProposal{Kind: LispProposalDelete, Key: "x", Value: "1"}},
		{"malformed value", LispProposal{Kind: LispProposalRemember, Key: "x", Value: "("}},
		{"non canonical value", LispProposal{Kind: LispProposalRemember, Key: "x", Value: "'x"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := NewLispMemoryOperation(LispEvaluation{Proposals: []LispProposal{test.proposal}}); !errors.Is(err, ErrInvalidProposal) {
				t.Fatalf("constructor error=%v, want ErrInvalidProposal", err)
			}
		})
	}
	if _, err := NewLispMemoryOperation(LispEvaluation{}); !errors.Is(err, ErrInvalidProposal) {
		t.Fatalf("empty proposal batch error=%v, want ErrInvalidProposal", err)
	}
}

func TestLispMemoryOperationPreservesProposalOrderAndCopiesInput(t *testing.T) {
	input := LispEvaluation{Proposals: []LispProposal{
		{Kind: LispProposalRemember, Key: "state", Value: "first"},
		{Kind: LispProposalDelete, Key: "state"},
		{Kind: LispProposalRemember, Key: "state", Value: "last"},
	}}
	operation, err := NewLispMemoryOperation(input)
	if err != nil {
		t.Fatal(err)
	}
	input.Proposals[0].Value = "tampered"
	draft := &MutableState{values: map[string]string{"state": "initial"}}
	if err := operation.Apply(draft); err != nil {
		t.Fatal(err)
	}
	if got, ok := draft.Value("state"); !ok || got != "last" {
		t.Fatalf("draft state=%q exists=%v, want last/true", got, ok)
	}
}
