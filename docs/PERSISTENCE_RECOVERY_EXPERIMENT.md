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

The GitHub Actions workflow per-benchmarks.yml runs a one-iteration smoke test on PRs and exposes a manual 30-sample campaign. A configured workflow does not mean the 30-sample campaign has run.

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
- 30 independent samples and complete raw output;
- recovery latency and p50/p95 transition latency;
- logical payload bytes versus retained file bytes versus physical allocated bytes;
- bytes per Record, envelope, commit, pin, index and Outbox state;
- storage growth under retry/lease churn;
- abrupt process termination and controlled corruption experiments;
- separate local Pebble, Cloudflare and mirror measurements.

No production throughput or performance superiority claim should be made until those measurements exist.
