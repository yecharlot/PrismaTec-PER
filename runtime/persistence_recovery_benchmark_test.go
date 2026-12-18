package per

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func persistenceExperimentDiskBytes(root string) (int64, error) {
	var total int64
	err := filepath.Walk(root, func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total, err
}

// BenchmarkPersistenceRecoveryArms compares equal durable workloads. Each
// benchmark operation creates a fresh store/checkpoint, applies 33 transitions,
// and closes the store. disk-B/op is retained file length, not physical writes.
func BenchmarkPersistenceRecoveryArms(b *testing.B) {
	const transitions = 32
	b.Run("conventional_atomic_snapshot", func(b *testing.B) {
		var lastDir string
		b.ResetTimer()
		for n := 0; n < b.N; n++ {
			b.StopTimer()
			dir := filepath.Join(b.TempDir(), fmt.Sprintf("control-%d", n))
			if err := os.MkdirAll(dir, 0o700); err != nil {
				b.Fatal(err)
			}
			lastDir = dir
			path := filepath.Join(dir, "checkpoint.json")
			checkpoint := conventionalCheckpoint{
				RootCID: "root:persistence-benchmark",
				State:   map[string]string{"counter": "0", "phase": "initialized"},
			}
			b.StartTimer()
			for i := 1; i <= transitions; i++ {
				checkpoint.Version = uint64(i)
				checkpoint.State["counter"] = fmt.Sprint(i)
				checkpoint.State["phase"] = "running"
				if err := writeConventionalCheckpoint(path, checkpoint); err != nil {
					b.Fatal(err)
				}
			}
			checkpoint.Version++
			checkpoint.State["phase"] = "completed"
			if err := writeConventionalCheckpoint(path, checkpoint); err != nil {
				b.Fatal(err)
			}
			b.StopTimer()
		}
		if size, err := persistenceExperimentDiskBytes(lastDir); err == nil {
			b.ReportMetric(float64(size), "disk-B/op")
		} else {
			b.Fatal(err)
		}
	})

	b.Run("per_ipfs_pebble", func(b *testing.B) {
		var lastDir string
		b.ResetTimer()
		for n := 0; n < b.N; n++ {
			b.StopTimer()
			dir := filepath.Join(b.TempDir(), fmt.Sprintf("per-%d", n))
			lastDir = dir
			store, err := OpenIPFSStore(dir)
			if err != nil {
				b.Fatal(err)
			}
			root := RootCID("root:persistence-benchmark")
			config := Config{
				Identity:      Identity{RootCID: root, NodeID: "node:benchmark", PeerID: "peer:benchmark"},
				Authority:     NewAuthority("owner", nil),
				Initial:       map[string]string{"counter": "0", "phase": "initialized"},
				Authenticator: allowAllAuthenticator{},
				Persister:     store,
				Outbox:        store,
			}
			entity, err := NewEntity(config)
			if err != nil {
				_ = store.Close()
				b.Fatal(err)
			}
			b.StartTimer()
			for i := 1; i <= transitions; i++ {
				_, err := entity.RequestTransition(context.Background(), TransitionRequest{
					ID:              fmt.Sprintf("benchmark-transition-%03d", i),
					ActorID:         "owner",
					Capability:      "write",
					ExpectedVersion: uint64(i - 1),
					Operation:       persistenceExperimentOperation{key: "counter", value: fmt.Sprint(i)},
				})
				if err != nil {
					_ = store.Close()
					b.Fatal(err)
				}
				if i == transitions {
					_, err = entity.RequestTransition(context.Background(), TransitionRequest{
						ID:              "benchmark-final-phase",
						ActorID:         "owner",
						Capability:      "write",
						ExpectedVersion: uint64(i),
						Operation:       persistenceExperimentOperation{key: "phase", value: "completed"},
					})
					if err != nil {
						_ = store.Close()
						b.Fatal(err)
					}
				}
			}
			if err := store.Close(); err != nil {
				b.Fatal(err)
			}
			b.StopTimer()
		}
		if size, err := persistenceExperimentDiskBytes(lastDir); err == nil {
			b.ReportMetric(float64(size), "disk-B/op")
		} else {
			b.Fatal(err)
		}
	})
}
