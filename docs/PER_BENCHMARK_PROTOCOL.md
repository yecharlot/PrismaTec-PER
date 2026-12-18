# PER benchmark protocol

## Purpose

This protocol measures explicit boundaries of the Go runtime. It does not claim production throughput or distributed capacity. Every result must identify the exact commit and environment.

## Existing benchmark groups

| Benchmark | Includes | Excludes |
|---|---|---|
| LispAI parse/evaluate | Fixed bounded parsing/evaluation fixtures | Persistence and network |
| Zyrion rule | Fixed rule evaluation | Mind orchestration and durable commits |
| In-memory transition | Validation, isolated draft, evidence and no-op persistence | Pebble, CID encoding, Outbox and network |
| Persistence recovery arms | 33 logical updates, fresh store/checkpoint setup and close | Recovery latency, physical write amplification and network |

The in-memory transition benchmark must never be reported as durable transition latency.

## Reproduction

```sh
go test ./runtime -run '^$' -bench 'Benchmark(LispAI|Zyrion|Transition)' -benchmem -count=5
go test ./runtime -run '^$' -bench '^BenchmarkPersistenceRecoveryArms$' -benchtime=30x -benchmem -count=30
```

The workflow .github/workflows/per-benchmarks.yml runs a bounded smoke test on pull requests and permits a manual repeated campaign. A configured workflow is not a completed measurement. Preserve raw output and environment metadata.

## Storage metrics must be separated

1. Logical payload bytes: serialized Record, Outbox envelope, commit, cognitive/AOS blocks and state blocks.
2. Datastore key/value bytes: key lengths plus values in the provider.
3. Retained file length: sum of regular file sizes after closing the local Pebble store; current disk-B/op measures this.
4. Filesystem allocated bytes: allocated blocks reported by the filesystem, not file lengths.
5. Physical write amplification: device-level writes, only when a reliable platform measurement exists.
6. Network bytes: request/response payloads, measured separately for Cloudflare or peer transfer.

Do not call one metric another. Go B/op and allocs/op measure runtime heap allocation, not persistent storage.

## Required environment record

- Commit SHA and branch.
- Go version, OS, architecture and kernel.
- CPU, RAM and storage medium.
- Power/thermal conditions and competing load.
- Exact command, GOMAXPROCS, benchtime and repetition count.
- ns/op, B/op, allocs/op, retained file bytes and sample dispersion.
- Fixture dimensions: transition count, Record size, cognitive/AOS attachments, retries and leases.

## Reporting

Report medians and dispersion for repeated samples. Keep raw output. Do not combine different commits, machines or provider modes. Run local Pebble, Cloudflare and mirror as separate arms; record remote quotas and request counts. Compare equivalent guarantees, or explicitly explain what extra information one arm retains.

## Next measurements

- Per-transition size breakdown: Record, nested Outbox copy, manifest, pins, indexes and Outbox state.
- Scaling across history lengths and Record payload sizes.
- Recovery latency as history grows.
- Lease/ack/retry churn and retained-state growth.
- Cloudflare request/SQL row/byte counts.
- Mirror partial-commit and reconciliation behavior.
- Physical storage allocation and device writes where measurable.
- Abrupt process termination and corruption tests.

A 30-sample persistence campaign was completed on 2026-12-18; see the results below.


## Persistence campaign result (2026-12-18)

Run on GitHub Actions, Linux amd64, Intel Xeon 6973P-C, Go 1.26.0:

```sh
go test ./runtime -run '^$' -bench '^BenchmarkPersistenceRecoveryArms$' -benchmem -count=30 -benchtime=30x
```

Each sample averages 30 operations; 30 samples per arm.

| Metric | Conventional atomic snapshot | PER content-addressed commits |
|---|---:|---:|
| Median ns/op | 31.18 ms | 21.98 ms |
| Range | 29.09–190.69 ms | 20.90–23.99 ms |
| Median disk-B/op | 99 B | 138,568 B |
| Median B/op | 62,739 B | 1,061,463 B |
| Median allocs/op | 721 | 8,004 |

One conventional sample is a large outlier; report medians, not means, as the central comparison. PER's median time was about 29.5% lower in this specific runner/workload, but that is not a general performance claim.

The file-length ratio (~1,400:1) is not semantically equivalent: the control retains only its final JSON checkpoint, while PER retains its full causal history and Outbox structures. The benchmark includes setup, 33 durable updates and close; it does not measure recovery latency. Functional recovery tests are separate. No user laptop, Cloudflare, physical disk allocation or device-write metrics were measured.

Raw logs: GitHub Actions workflow run 50304685396, job 155167274372, in the repository's Actions history.
