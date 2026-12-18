package per

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

const persistenceBenchmarkTransitions = 32

func persistenceBenchmarkState(counter int, phase string) map[string]string {
	return map[string]string{
		"counter": fmt.Sprint(counter),
		"phase":   phase,
	}
}

func directoryFileBytes(root string) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	return total, err
}

// BenchmarkPersistenceRecoveryArms measures one complete 33-update workload
// per operation. Both arms perform durable local writes and use the same
// logical state sequence. Run with -benchtime=10x or -benchtime=30x to bound
// runtime and obtain repeated independent trials.
func BenchmarkPersistenceRecoveryArms(b *testing.B) {
	b.Run("conventional_atomic_snapshot", func(b *testing.B) {
		rootDir := b.TempDir()
		var retainedBytes int64
		b.ReportAllocs()
		b.ResetTimer()
		for trial := 0; trial < b.N; trial++ {
			trialDir, err := os.MkdirTemp(rootDir, "control-")
			if err != nil {
				b.Fatal(err)
			}
			checkpointPath := filepath.Join(trialDir, "checkpoint.json")
			checkpoint := conventionalCheckpoint{
				RootCID: "root:persistence-benchmark",
				State:   persistenceBenchmarkState(0, "initialized"),
			}
			if err := writeConventionalCheckpoint(checkpointPath, checkpoint); err != nil {
				b.Fatal(err)
			}
			for i := 1; i <= persistenceBenchmarkTransitions; i++ {
				checkpoint.Version = uint64(i)
				checkpoint.State = persistenceBenchmarkState(i, "running")
				if i == persistenceBenchmarkTransitions {
					checkpoint.Version++
					checkpoint.State = persistenceBenchmarkState(i, "completed")
				}
				if err := writeConventionalCheckpoint(checkpointPath, checkpoint); err != nil {
					b.Fatal(err)
				}
			}
			size, err := directoryFileBytes(trialDir)
			if err != nil {
				b.Fatal(err)
			}
			retainedBytes += size
			if err := os.RemoveAll(trialDir); err != nil {
				b.Fatal(err)
			}
		}
		b.StopTimer()
		b.ReportMetric(float64(retainedBytes)/float64(b.N), "disk-B/op")
	})

	b.Run("PER_content_addressed_commits", func(b *testing.B) {
		rootDir := b.TempDir()
		var retainedBytes int64
		b.ReportAllocs()
		b.ResetTimer()
		for trial := 0; trial < b.N; trial++ {
			trialDir, err := os.MkdirTemp(rootDir, "per-")
			if err != nil {
				b.Fatal(err)
			}
			store, err := OpenIPFSStore(filepath.Join(trialDir, "store"))
			if err != nil {
				b.Fatal(err)
			}
			root := RootCID(fmt.Sprintf("root:persistence-benchmark:%d", trial))
			config := Config{
				Identity:      Identity{RootCID: root, NodeID: "node:benchmark", PeerID: "peer:benchmark"},
				Authority:     NewAuthority("owner", nil),
				Initial:       persistenceBenchmarkState(0, "initialized"),
				Authenticator: allowAllAuthenticator{},
				Persister:     store,
				Outbox:        store,
			}
			entity, err := NewEntity(config)
			if err != nil {
				_ = store.Close()
				b.Fatal(err)
			}
			for i := 1; i <= persistenceBenchmarkTransitions; i++ {
				phase := "running"
				key, value := "counter", fmt.Sprint(i)
				if i == persistenceBenchmarkTransitions {
					phase, key, value = "completed", "phase", "completed"
				}
				_, err := entity.RequestTransition(context.Background(), TransitionRequest{
					ID:              fmt.Sprintf("benchmark-%03d", i),
					ActorID:         "owner",
					Capability:      "write",
					ExpectedVersion: uint64(i - 1),
					Operation:       persistenceExperimentOperation{key: key, value: value},
				})
				if err != nil {
					_ = store.Close()
					b.Fatalf("PER transition %d: %v", i, err)
				}
				_ = phase
			}
			if err := store.Close(); err != nil {
				b.Fatal(err)
			}
			size, err := directoryFileBytes(filepath.Join(trialDir, "store"))
			if err != nil {
				b.Fatal(err)
			}
			retainedBytes += size
			if err := os.RemoveAll(trialDir); err != nil {
				b.Fatal(err)
			}
		}
		b.StopTimer()
		b.ReportMetric(float64(retainedBytes)/float64(b.N), "disk-B/op")
	})
}
