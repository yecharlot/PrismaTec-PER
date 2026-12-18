# Persistence and recovery experiment (Experiment 1)

## Research question

Under the same deterministic workload, does a PER-backed persistent entity recover its committed state and identity as faithfully as a conventional application that atomically replaces a serialized state snapshot? What additional continuity evidence does PER recover?

This experiment is deliberately falsifiable. It does **not** assume PER is faster, more reliable, or superior. The conventional control is also durable: each checkpoint is written to a temporary file, fsynced, atomically renamed, and the containing directory is synced.

## Arms

- **Control — conventional snapshot:** a single JSON checkpoint containing RootCID, version, and the complete application state. Each update atomically replaces the previous checkpoint.
- **Treatment — PER:** the same initial state and logical updates are committed through `Entity.RequestTransition` to `IPFSStore` (CID-addressed blocks, entity commit history, and outbox). Recovery uses a newly opened store and `RecoverEntity`.

Both arms use the same initial state and the same 33 logical transitions: 32 counter increments followed by a phase change. They run on the same host and local filesystem. The control persists the complete snapshot on every transition; PER persists its commit and content-addressed blocks.

## Correctness and recovery test

The automated test applies 32 ordered counter transitions and a final phase change. It then closes the PER store, reopens it as a new store instance, and reconstructs the entity. The control is independently loaded from its checkpoint file. The test compares:

1. exact application state;
2. committed version;
3. stable RootCID;
4. PER causal-history length.

Run:

```bash
go test ./runtime -run '^TestPersistenceRecoveryExperiment$' -count=1 -v
```

For broader regression coverage:

```bash
go test ./runtime -count=1
go test ./... -count=1
```

## Write benchmark

The benchmark `BenchmarkPersistenceRecoveryArms` executes the same 33 durable updates per benchmark operation for both arms. It reports Go's standard `ns/op`, `B/op`, and `allocs/op`, plus `disk-B/op` (sum of file lengths after closing the store/checkpoint). The disk metric is retained file length, not physical device allocation or total write amplification.

A bounded 30-trial run:

```bash
go test ./runtime -run '^$' -bench '^BenchmarkPersistenceRecoveryArms$' -benchtime=30x -count=1
```

For repeated independent samples:

```bash
go test ./runtime -run '^$' -bench '^BenchmarkPersistenceRecoveryArms$' -benchtime=30x -count=30
```

This benchmark measures the complete write workload and close operation. It does **not** measure recovery latency, p95 transition latency, physical disk writes, or power-loss durability. Preserve raw output and record hardware, Go version, filesystem, workload size, and cache conditions before comparing results. Do not compare a durable PER store against volatile RAM and call that a fair baseline.

## Further metrics and failure injection

For a publishable comparison, separately measure:

- recovery latency (median, p95);
- per-transition latency distribution (median, p95);
- physical bytes written, if the platform exposes a reliable measurement;
- exact state recovery rate and identity continuity rate;
- number of verified causal records recovered;
- behavior under injected termination at several commit boundaries.

The first automated test models a clean process/store restart after all writes. It does not yet simulate power loss, torn writes, corrupted media, host loss, multi-node failover, or IPFS network recovery. Those are separate test conditions.

Expected neutral result: both arms should recover the same final application state and stable logical identity. PER should additionally reconstruct its committed causal history. This does not by itself prove a reliability advantage; it shows that the runtime's recovery contract works under the tested local restart scenario.

## Scope and limitations

- Local Pebble storage only; no Cloudflare or network path in this test.
- No LLM or world-model prediction is involved yet. The experiment isolates persistence from inference.
- The conventional control is a durable atomic snapshot, not an intentionally weak in-memory-only baseline.
- Performance superiority is an open hypothesis until repeated measurements are collected.
