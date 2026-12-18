# Persistence and recovery experiment (Experiment 1)

## Research question

Under the same deterministic workload, does a PER-backed persistent entity recover its committed state and identity as faithfully as a conventional application that atomically replaces a serialized state snapshot? What additional continuity evidence does PER recover?

This experiment is falsifiable. It does **not** assume PER is faster, more reliable, or superior. The conventional control is durable: each checkpoint is written to a temporary file, fsynced, atomically renamed, and the containing directory is synced.

## Experimental arms

- **Control — conventional snapshot:** one JSON checkpoint containing RootCID, version, and complete application state. Each update atomically replaces the previous checkpoint.
- **Treatment — PER:** the same initial state and logical updates are committed through `Entity.RequestTransition` to `IPFSStore` (CID-addressed blocks, entity commit history, and outbox). Recovery uses a newly opened store and `RecoverEntity`.

Both arms use the same initial state and 33 logical transitions: 32 counter increments followed by a phase change. They run on the same host and local filesystem.

## Functional recovery tests

The functional experiment applies the 33 updates, closes the PER store, reopens it as a new store instance, and reconstructs the entity. It compares exact application state, committed version, stable RootCID, and PER causal-history length.

Run:

```bash
go test ./runtime -run '^TestPersistenceRecoveryExperiment$' -count=1 -v
go test ./runtime -run 'TestPersistenceRecovery(AtTransitionBoundaries|RepeatedCommittedBoundaries)$' -count=1 -v
```

The failure-boundary tests cover:
- An operation mutates its candidate state and then returns an injected error. After close/reopen, the failed transition must not appear in recovered state, version, or history.
- A successful commit survives close/reopen.
- Eight repeated commit/restart/recovery cycles preserve the committed version.

These are deterministic tests at the transition API boundary. They are **not** equivalent to killing the process at an arbitrary instruction, cutting power during fsync, or corrupting storage media.

## Benchmark protocol

The single benchmark implementation is `runtime/persistence_recovery_benchmark_test.go`, with one declaration of `BenchmarkPersistenceRecoveryArms`.

Each benchmark operation performs the same 33 durable logical updates in both arms. The timed interval includes trial-directory creation, PER store open, entity initialization, all transitions, and store close. The control includes directory/checkpoint creation and all atomic snapshot writes. Both arms report Go allocation metrics. The additional `disk-B/op` metric is retained file length after close; it is **not** physical device allocation or total write amplification.

Quick CI smoke run:

```bash
go test ./runtime -run '^$' -bench '^BenchmarkPersistenceRecoveryArms$' -benchtime=1x -benchmem -count=1
```

Thirty independent samples, each with 30 benchmark operations:

```bash
go test ./runtime -run '^$' -bench '^BenchmarkPersistenceRecoveryArms$' -benchtime=30x -benchmem -count=30
```

Preserve the complete raw output. Record CPU, RAM, Go version, OS, filesystem, storage device, and whether the machine was under other load. Compare medians and dispersion across the 30 samples. Do not infer performance from one run.

## What this experiment does and does not establish

The functional tests establish local process/store recovery for the tested paths and that PER recovers causal history in addition to the final application state. They do not establish a performance advantage.

The benchmark measures the complete write workload and close operation. It does **not** measure recovery latency, p95 transition latency, physical disk writes, power-loss durability, or multi-node failover.

For a stronger publication-grade comparison, separately measure:
- recovery latency (median and p95);
- per-transition latency distribution (median and p95);
- physical bytes written, if the platform exposes a reliable measurement;
- exact state recovery rate and identity continuity rate;
- number of verified causal records recovered;
- behavior under abrupt process termination at multiple commit boundaries.

## Scope and limitations

- Local Pebble storage only; no Cloudflare or network path in this experiment.
- No LLM or world-model prediction is involved; the experiment isolates persistence from inference.
- The conventional control is a durable atomic snapshot, not an intentionally weak in-memory-only baseline.
- No arbitrary process kill, power loss, torn write, corrupted media, host loss, multi-node failover, or IPFS network recovery is simulated.
- Performance superiority remains an open hypothesis until repeated measurements are collected and analyzed.
