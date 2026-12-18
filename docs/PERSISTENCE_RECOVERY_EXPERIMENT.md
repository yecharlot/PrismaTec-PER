# Persistence and recovery experiment (Experiment 1)

## Research question

Under the same deterministic workload, does a PER-backed persistent entity recover its committed state and identity as faithfully as a conventional application that atomically replaces a serialized state snapshot? What additional continuity evidence does PER recover?

This experiment is deliberately falsifiable. It does **not** assume PER is faster, more reliable, or superior. The conventional control is also durable: each checkpoint is written to a temporary file, fsynced, atomically renamed, and the containing directory is synced.

## Arms

- **Control — conventional snapshot:** a single JSON checkpoint containing RootCID, version, and the complete application state. Each update atomically replaces the previous checkpoint.
- **Treatment — PER:** the same initial state and logical updates are committed through `Entity.RequestTransition` to `IPFSStore` (CID-addressed blocks, entity commit history, and outbox). Recovery uses a newly opened store and `RecoverEntity`.

Both arms run in the same process, on the same host and local filesystem, with the same deterministic workload. The PER arm receives one additional final state transition so the recovered application state can be compared exactly with the control checkpoint.

## Workload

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

## Metrics for the research report

The test currently establishes correctness properties, not a performance result. For a publishable comparison, repeat at least 30 independent trials and record:

- recovery latency (median, p95);
- checkpoint/commit latency per transition (median, p95);
- bytes written and bytes retained per trial;
- exact state recovery rate;
- identity continuity rate;
- number of verified causal records recovered;
- behavior under injected termination at several commit boundaries.

Report hardware, Go version, filesystem, workload size, and whether caches were warm. Keep the workload and hardware identical across arms. Do not compare a durable PER store against volatile RAM and call that a fair baseline.

## Failure injection and interpretation

The first automated test models a clean process/store restart after all writes. It does not yet simulate power loss, torn writes, corrupted media, host loss, multi-node failover, or IPFS network recovery. Those are separate test conditions.

Expected neutral result: both arms should recover the same final application state and stable logical identity. PER should additionally reconstruct its committed causal history. This does not by itself prove a reliability advantage; it shows that the runtime's recovery contract works under the tested local restart scenario.

## Scope and limitations

- Local Pebble storage only; no Cloudflare or network path in this test.
- No LLM or world-model prediction is involved yet. The experiment isolates persistence from inference.
- The conventional control is a durable atomic snapshot, not an intentionally weak in-memory-only baseline.
- Performance superiority is an open hypothesis until repeated measurements are collected.
