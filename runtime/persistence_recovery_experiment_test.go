package per

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type persistenceExperimentOperation struct {
	key, value string
}

func (op persistenceExperimentOperation) Apply(state *MutableState) error {
	state.Set(op.key, op.value)
	return nil
}

type conventionalCheckpoint struct {
	RootCID string            `json:"root_cid"`
	Version uint64            `json:"version"`
	State   map[string]string `json:"state"`
}

// writeConventionalCheckpoint models a conventional application snapshot:
// one serialized state document, atomically replaced after each successful update.
func writeConventionalCheckpoint(path string, checkpoint conventionalCheckpoint) error {
	data, err := json.Marshal(checkpoint)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	file, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err = file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err = file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmp, path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func readConventionalCheckpoint(path string) (conventionalCheckpoint, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return conventionalCheckpoint{}, err
	}
	var checkpoint conventionalCheckpoint
	err = json.Unmarshal(data, &checkpoint)
	return checkpoint, err
}

// TestPersistenceRecoveryExperiment compares identical deterministic workloads:
// conventional durable snapshot replacement versus PER content-addressed commits
// followed by RecoverEntity in a fresh store instance. It intentionally tests
// local crash/restart recovery, not network replication or distributed failover.
func TestPersistenceRecoveryExperiment(t *testing.T) {
	ctx := context.Background()
	root := RootCID("root:persistence-recovery-experiment")
	initial := map[string]string{"counter": "0", "phase": "initialized"}
	const transitions = 32

	controlPath := filepath.Join(t.TempDir(), "control", "checkpoint.json")
	if err := os.MkdirAll(filepath.Dir(controlPath), 0o700); err != nil {
		t.Fatal(err)
	}
	control := conventionalCheckpoint{
		RootCID: string(root),
		State:   map[string]string{"counter": "0", "phase": "initialized"},
	}
	if err := writeConventionalCheckpoint(controlPath, control); err != nil {
		t.Fatal(err)
	}

	perPath := filepath.Join(t.TempDir(), "per-store")
	store, err := OpenIPFSStore(perPath)
	if err != nil {
		t.Fatal(err)
	}
	config := Config{
		Identity:      Identity{RootCID: root, NodeID: "node:experiment", PeerID: "peer:experiment"},
		Authority:     NewAuthority("owner", nil),
		Initial:       initial,
		Authenticator: allowAllAuthenticator{},
		Persister:     store,
		Outbox:        store,
	}
	entity, err := NewEntity(config)
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}

	for i := 1; i <= transitions; i++ {
		value := fmt.Sprint(i)
		next := conventionalCheckpoint{
			RootCID: string(root),
			Version: uint64(i),
			State:   map[string]string{"counter": value, "phase": "running"},
		}
		if err := writeConventionalCheckpoint(controlPath, next); err != nil {
			t.Fatal(err)
		}

		_, err := entity.RequestTransition(ctx, TransitionRequest{
			ID:              fmt.Sprintf("experiment-transition-%03d", i),
			ActorID:         "owner",
			Capability:      "write",
			ExpectedVersion: uint64(i - 1),
			Operation:       persistenceExperimentOperation{key: "counter", value: value},
		})
		if err != nil {
			t.Fatalf("PER transition %d: %v", i, err)
		}
		if i == transitions {
			_, err = entity.RequestTransition(ctx, TransitionRequest{
				ID:              "experiment-final-phase",
				ActorID:         "owner",
				Capability:      "write",
				ExpectedVersion: uint64(i),
				Operation:       persistenceExperimentOperation{key: "phase", value: "completed"},
			})
			if err != nil {
				t.Fatalf("PER final transition: %v", err)
			}
			next.Version++
			next.State["phase"] = "completed"
			if err := writeConventionalCheckpoint(controlPath, next); err != nil {
				t.Fatal(err)
			}
		}
	}

	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenIPFSStore(perPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	recoveryConfig := config
	recoveryConfig.Persister, recoveryConfig.Outbox = reopened, reopened
	recovered, err := RecoverEntity(ctx, recoveryConfig)
	if err != nil {
		t.Fatalf("PER recovery: %v", err)
	}

	controlRecovered, err := readConventionalCheckpoint(controlPath)
	if err != nil {
		t.Fatalf("conventional recovery: %v", err)
	}

	perSnapshot := recovered.Snapshot()
	if perSnapshot.Version != controlRecovered.Version {
		t.Fatalf("version mismatch: PER=%d conventional=%d", perSnapshot.Version, controlRecovered.Version)
	}
	if !reflect.DeepEqual(perSnapshot.Data(), controlRecovered.State) {
		t.Fatalf("state mismatch: PER=%v conventional=%v", perSnapshot.Data(), controlRecovered.State)
	}
	if string(recovered.Identity().RootCID) != controlRecovered.RootCID {
		t.Fatalf("identity mismatch: PER=%q conventional=%q", recovered.Identity().RootCID, controlRecovered.RootCID)
	}
	if got, want := len(recovered.History()), int(perSnapshot.Version); got != want {
		t.Fatalf("PER causal history length=%d, want %d", got, want)
	}
	t.Logf("RECOVERY_RESULT control=exact_snapshot per=exact_snapshot root_identity=preserved per_version=%d per_history=%d", perSnapshot.Version, len(recovered.History()))
}
