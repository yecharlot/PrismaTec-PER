package per

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

var errInjectedTransitionFailure = errors.New("injected transition failure")

type failureInjectionOperation struct {
	value string
	fail  bool
}

func (op failureInjectionOperation) Apply(state *MutableState) error {
	state.Set("checkpoint", op.value)
	if op.fail {
		return errInjectedTransitionFailure
	}
	return nil
}

func TestPersistenceRecoveryAtTransitionBoundaries(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		failOperation bool
		wantVersion   uint64
		wantValue     string
		wantHistory   int
	}{
		{
			name:          "failure_before_commit_keeps_previous_state",
			failOperation: true,
			wantVersion:   0,
			wantValue:     "initial",
			wantHistory:   0,
		},
		{
			name:        "restart_after_commit_recovers_committed_state",
			wantVersion: 1,
			wantValue:   "committed",
			wantHistory: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			root := RootCID("root:persistence-boundary:" + tt.name)
			dataDir := filepath.Join(t.TempDir(), "store")
			store, err := OpenIPFSStore(dataDir)
			if err != nil {
				t.Fatal(err)
			}
			config := Config{
				Identity:      Identity{RootCID: root, NodeID: "node:failure-injection", PeerID: "peer:failure-injection"},
				Authority:     NewAuthority("owner", nil),
				Initial:       map[string]string{"checkpoint": "initial"},
				Authenticator: allowAllAuthenticator{},
				Persister:     store,
				Outbox:        store,
			}
			entity, err := NewEntity(config)
			if err != nil {
				_ = store.Close()
				t.Fatal(err)
			}

			operation := failureInjectionOperation{value: "committed", fail: tt.failOperation}
			_, transitionErr := entity.RequestTransition(ctx, TransitionRequest{
				ID:              "failure-injection-transition",
				ActorID:         "owner",
				Capability:      "write",
				ExpectedVersion: 0,
				Operation:       operation,
			})
			if tt.failOperation {
				if !errors.Is(transitionErr, errInjectedTransitionFailure) {
					_ = store.Close()
					t.Fatalf("expected injected failure, got %v", transitionErr)
				}
			} else if transitionErr != nil {
				_ = store.Close()
				t.Fatalf("commit transition: %v", transitionErr)
			}

			// Closing immediately after the transition outcome models process loss
			// at the observable boundary: either no commit, or a completed commit.
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
			reopened, err := OpenIPFSStore(dataDir)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()

			recoveryConfig := config
			recoveryConfig.Persister, recoveryConfig.Outbox = reopened, reopened
			recovered, err := RecoverEntity(ctx, recoveryConfig)
			if err != nil {
				t.Fatalf("recover after injected boundary: %v", err)
			}
			snapshot := recovered.Snapshot()
			if snapshot.Version != tt.wantVersion {
				t.Fatalf("recovered version=%d, want %d", snapshot.Version, tt.wantVersion)
			}
			if got := snapshot.Data()["checkpoint"]; got != tt.wantValue {
				t.Fatalf("recovered checkpoint=%q, want %q", got, tt.wantValue)
			}
			if got := len(recovered.History()); got != tt.wantHistory {
				t.Fatalf("recovered history length=%d, want %d", got, tt.wantHistory)
			}
			t.Logf("FAILURE_BOUNDARY_RESULT case=%s version=%d checkpoint=%s history=%d", tt.name, snapshot.Version, snapshot.Data()["checkpoint"], len(recovered.History()))
		})
	}
}

func TestPersistenceRecoveryRepeatedCommittedBoundaries(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	root := RootCID("root:persistence-repeated-boundaries")
	dataDir := filepath.Join(t.TempDir(), "store")
	store, err := OpenIPFSStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	config := Config{
		Identity:      Identity{RootCID: root, NodeID: "node:repeated-boundaries", PeerID: "peer:repeated-boundaries"},
		Authority:     NewAuthority("owner", nil),
		Initial:       map[string]string{"checkpoint": "0"},
		Authenticator: allowAllAuthenticator{},
		Persister:     store,
		Outbox:        store,
	}
	entity, err := NewEntity(config)
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}

	const commits = 8
	for i := 1; i <= commits; i++ {
		_, err := entity.RequestTransition(ctx, TransitionRequest{
			ID:              fmt.Sprintf("boundary-%02d", i),
			ActorID:         "owner",
			Capability:      "write",
			ExpectedVersion: uint64(i - 1),
			Operation:       failureInjectionOperation{value: fmt.Sprint(i)},
		})
		if err != nil {
			_ = store.Close()
			t.Fatalf("commit %d: %v", i, err)
		}
		if err := store.Close(); err != nil {
			t.Fatalf("close after commit %d: %v", i, err)
		}
		store, err = OpenIPFSStore(dataDir)
		if err != nil {
			t.Fatalf("reopen after commit %d: %v", i, err)
		}
		config.Persister, config.Outbox = store, store
		entity, err = RecoverEntity(ctx, config)
		if err != nil {
			_ = store.Close()
			t.Fatalf("recover after commit %d: %v", i, err)
		}
		if got := entity.Snapshot().Version; got != uint64(i) {
			_ = store.Close()
			t.Fatalf("after boundary %d recovered version=%d", i, got)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	t.Logf("REPEATED_BOUNDARY_RESULT commits=%d restarts=%d", commits, commits)
}
