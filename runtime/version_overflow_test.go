package per

import (
	"context"
	"errors"
	"testing"
)

func TestRequestTransitionRejectsVersionOverflow(t *testing.T) {
	// ES: El contador de evolución no puede volver a cero por overflow.
	// EN: The evolution counter must never wrap back to zero.
	fixture := newTestFixture(t, map[string]string{"value": "stable"})
	fixture.entity.version = ^uint64(0)
	operationRan := false
	request := validRequest("version-overflow", ^uint64(0), testOperation(func(state *MutableState) error {
		operationRan = true
		state.Set("value", "must-not-commit")
		return nil
	}))
	if _, err := fixture.entity.RequestTransition(context.Background(), request); !errors.Is(err, ErrVersionExhausted) {
		t.Fatalf("RequestTransition() error = %v, want %v", err, ErrVersionExhausted)
	}
	if operationRan {
		t.Fatal("operation ran after version exhaustion")
	}
	if got, _ := fixture.entity.Snapshot().Value("value"); got != "stable" {
		t.Fatalf("committed value = %q, want stable", got)
	}
	if got := fixture.entity.Snapshot().Version; got != ^uint64(0) {
		t.Fatalf("committed version = %d, want max uint64", got)
	}
	if len(fixture.store.snapshot()) != 0 || len(fixture.repl.snapshot()) != 0 || len(fixture.entity.History()) != 0 {
		t.Fatal("version overflow crossed a commit boundary")
	}
}
