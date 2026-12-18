# Persistence and recovery experiment

## Research question

Under the same deterministic workload, does a PER-backed entity recover its committed state and identity as faithfully as an application that atomically replaces a serialized snapshot? What additional causal history does PER recover?

The experiment is falsifiable. It does not assume PER is faster, smaller or superior.

## Workload and arms

Both arms apply 33 logical updates: 32 counter increments and one final phase change.

- Control: a JSON checkpoint containing RootCID, version and complete application state. Every update atomically replaces the prior checkpoint using temp file, fsync, rename and directory sync.
- PER: RequestTransition commits the same logical updates through IPFSStore; recovery opens a new store and calls RecoverEntity.

These arms do not persist equivalent information. The control retains only its latest snapshot, while PER retains causal transition history, Record blocks, Outbox envelopes, commit manifests, indexes and retention markers. The size comparison measures different guarantees, not a like-for-like encoding contest.

## Functional recovery evidence

Tests verify exact application state, version, stable RootCID and recovered PER history after close/reopen. Failure-boundary tests inject an operation error before commit, verify that it does not advance state, then test successful commits and repeated close/reopen recovery.

These are controlled API/store restart tests. They are not arbitrary process termination, power-loss, torn-write, physical-media corruption, host-loss or multi-node failover tests.

## Benchmark implementation and interpretation

The single benchmark is runtime/persistence_recovery_benchmark_test.go, BenchmarkPersistenceRecoveryArms.

- Each arm performs 33 logical updates.
- The timed interval includes setup, writes and close.
- disk-B/op sums regular-file lengths remaining in the trial directory after close, divided by benchmark operations.
- It is not filesystem allocated blocks, physical device writes, WAL write amplification, network transfer size or useful payload size.
- Go B/op and allocs/op are heap allocation metrics, not persistent bytes.

Commands:

```sh
go test ./runtime -run '^TestPersistenceRecoveryExperiment$' -count=1 -v
go test ./runtime -run 'TestPersistenceRecovery(AtTransitionBoundaries|RepeatedCommittedBoundaries)$' -count=1 -v
go test ./runtime -run '^$' -bench '^BenchmarkPersistenceRecoveryArms$' -benchtime=1x -benchmem -count=1
go test ./runtime -run '^$' -bench '^BenchmarkPersistenceRecoveryArms$' -benchtime=30x -benchmem -count=30
```

The GitHub Actions workflow per-benchmarks.yml runs a one-iteration smoke test on ordinary PRs and exposes a manual repeated campaign. The dedicated research PR campaign completed on 2026-12-18; results follow.

## Preliminary smoke result

One recorded single-iteration smoke run on Linux amd64, Intel Xeon 6975P-C, Go 1.26.0 reported:

| Metric | Conventional snapshot | PER content-addressed commits |
|---|---:|---:|
| Time/op | 8.81 ms | 9.51 ms |
| Retained file length/op | 99 B | 138,076 B |
| Go B/op | 74,816 | 1,209,200 |
| Go allocs/op | 792 | 9,670 |

This is one iteration and is not statistically reliable. It indicates overhead worth investigating, not a final performance ratio. The control stores only the final checkpoint; PER stores the complete history and Outbox. No performance superiority is established.

## Source-inspection findings

The current code serializes the Record as its own block and embeds the same Record in the serialized Outbox envelope. Outbox claim/retry/ack operations create new immutable state blocks and update a mutable pointer. Pins retain these blocks. No block garbage-collection lifecycle is implemented. These facts explain structural overhead but do not quantify a user's actual data directory.

See docs/STORAGE_AUDIT.md for the inventory and evidence boundaries.

## Open measurements

A robust evaluation still needs:
- Retained raw output for reproducibility and dispersion analysis;
- recovery latency and p50/p95 transition latency;
- logical payload bytes versus retained file bytes versus physical allocated bytes;
- bytes per Record, envelope, commit, pin, index and Outbox state;
- storage growth under retry/lease churn;
- abrupt process termination and controlled corruption experiments;
- separate local Pebble, Cloudflare and mirror measurements.

No production throughput or performance superiority claim should be made until those measurements exist.


## Completed 30-sample campaign (2026-12-18)

The dedicated GitHub Actions run executed:

```sh
go test ./runtime -run '^$' -bench '^BenchmarkPersistenceRecoveryArms$' -benchmem -count=30 -benchtime=30x
```

Environment: Linux amd64, Intel Xeon 6973P-C, Go 1.26.0. Each sample contains 30 benchmark operations; 30 samples were collected for each arm.

| Metric | Conventional atomic snapshot | PER content-addressed commits |
|---|---:|---:|
| Median time/sample | 31.18 ms | 21.98 ms |
| Min–max time/sample | 29.09–190.69 ms | 20.90–23.99 ms |
| Median retained file length | 99 B | 138,568 B |
| Median Go heap allocated | 62,739 B | 1,061,463 B |
| Median allocations | 721 | 8,004 |

The control has a large timing outlier at 190.69 ms, so its mean is not representative; the median is used. PER's median was about 29.5% lower in this particular CI workload. Do not generalize this result to other machines or workloads.

PER retained about 1,400 times as many file bytes as the control. This is an intentionally non-equivalent semantic comparison: the control retains only the final snapshot; PER retains causal history and Outbox-related structures. It does not show that PER is intrinsically 1,400 times less efficient for equivalent information.

**Benchmark boundary:** the benchmark itself times fresh-store/checkpoint setup, 33 durable updates and close. It does not measure `RecoverEntity` latency. Functional recovery correctness is established by separate tests; recovery performance remains open.

The run was executed on GitHub-hosted CI, not the user's laptop, and did not touch the live Pebble directory or Cloudflare provider.
