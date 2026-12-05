package per

import (
	"context"
	"errors"
	"testing"
)

func TestZyrionTrueInvariantGovernsEntityTransitions(t *testing.T) {
	evaluator := func(snapshot Snapshot) (ZyrionResult, error) {
		value, _ := snapshot.Value("status")
		root := ZyrionFrame{Key: "root", Input: value}
		return EvaluateZyrion(context.Background(), root, func(_ context.Context, frame ZyrionFrame) (ZyrionStep, error) {
			if frame.Key == "root" {
				next := ZyrionFrame{Key: "detail", Input: frame.Input}
				return ZyrionStep{Value: ZyrionIndeterminate, Next: &next}, nil
			}
			if frame.Input == "ready" {
				return ZyrionStep{Value: ZyrionTrue}, nil
			}
			return ZyrionStep{Value: ZyrionFalse}, nil
		}, ZyrionLimits{MaxDepth: 4, MaxSteps: 4})
	}
	entity, err := NewEntity(Config{
		Identity: Identity{RootCID: "root:zyrion-invariant", NodeID: "node:zyrion-invariant", PeerID: "peer:zyrion-invariant"},
		Authority: NewAuthority("owner", map[string][]string{"owner": {"write"}}),
		Initial: map[string]string{"status": "ready"},
		Authenticator: allowAllAuthenticator{},
		Persister: discardPersister{},
		Replicator: discardReplicator{},
		Invariants: []Invariant{ZyrionTrueInvariant("status-ready", evaluator)},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = entity.RequestTransition(context.Background(), TransitionRequest{
		ID: "status-not-ready", ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: setStatusOperation{value: "blocked"},
	})
	if !errors.Is(err, ErrZyrionInvariantRejected) {
		t.Fatalf("transition error = %v, want Zyrion invariant rejection", err)
	}
	if got, _ := entity.Snapshot().Value("status"); got != "ready" {
		t.Fatalf("rejected transition changed committed state: %q", got)
	}
}

type setStatusOperation struct { value string }
func (op setStatusOperation) Apply(state *MutableState) error {
	state.Set("status", op.value)
	return nil
}

func TestZyrionTrueInvariantRejectsUnresolvedTwo(t *testing.T) {
	invariant := ZyrionTrueInvariant("cannot-resolve", func(Snapshot) (ZyrionResult, error) {
		return ZyrionResult{Value: ZyrionIndeterminate, Resolved: false}, nil
	})
	err := invariant(Snapshot{Version: 0, values: map[string]string{}})
	if !errors.Is(err, ErrZyrionInvariantRejected) {
		t.Fatalf("error = %v, want unresolved rejection", err)
	}
}
