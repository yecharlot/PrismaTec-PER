# PER benchmark protocol

## Purpose

This protocol establishes repeatable measurements for the current Go reference runtime. It does not claim production throughput or distributed-system capacity. Benchmarks must be run against a recorded commit and environment.

## Available benchmark cases

The first benchmark suite lives in `runtime/benchmark_test.go`:

| Benchmark | Measures | Excludes |
|---|---|---|
| `BenchmarkLispAIParse` | Parsing a fixed bounded LispAI expression | Evaluation, persistence |
| `BenchmarkLispAIEvaluate` | Evaluation of a pre-parsed expression | Parsing, entity transitions, persistence |
| `BenchmarkZyrionRule` | Two-condition rule evaluation over a fixed immutable snapshot | Mind orchestration, fractal resolver, persistence |
| `BenchmarkTransitionInMemoryPersister` | Transition validation, isolated draft, evidence creation and in-memory commit with a no-op persister | Disk durability, IPFS encoding, outbox delivery, network replication |

The transition benchmark intentionally uses a no-op persister. It must not be reported as durable transition latency.

## Reproduction

From the repository root:

```sh
go test ./runtime -run '^$' -bench 'Benchmark(LispAI|Zyrion|Transition)' -benchmem -count=5
```

For longer runs:

```sh
go test ./runtime -run '^$' -bench 'Benchmark(LispAI|Zyrion|Transition)' -benchmem -count=10 -benchtime=3s
```

Record the exact command and the full output. Do not mix results from different commits or machines.

## Required environment record

For each report, include:

- Commit SHA and branch.
- Go toolchain version.
- Operating system, architecture and kernel.
- CPU model and logical core count.
- RAM and storage medium.
- Power mode / thermal conditions when known.
- Exact command, `GOMAXPROCS`, and benchmark duration.
- `ns/op`, `B/op`, `allocs/op`, run count and observed variance.

Run on an otherwise idle machine. Avoid comparing results collected under different power/thermal conditions without noting the difference.

## Next benchmark increments

Only add the next group when its fixture can represent the intended boundary:

1. **Mind:** fixed belief set and versioned rules; report evidence count and rule count.
2. **Fractal Zyrion:** determinate and unresolved-2 cases, with explicit max depth/step budgets.
3. **Recovery:** separate in-memory DAG verification from disk-backed Pebble recovery; vary history length and block count.
4. **Entity synchronization:** separate manifest exchange, block transfer, validation and install; use deterministic local peer fixtures.
5. **Durable transition:** use a real temporary Pebble/IPFS datastore and report sync mode; measure commit and recovery separately.
6. **Network replication:** use two independent processes and report payload size, peer topology, RTT and retransmission conditions.

Do not combine these costs into one opaque number. A result is useful only when its boundary and fixture are reproducible.

## Reporting template

| Field | Value |
|---|---|
| Commit SHA | |
| Date / timezone | |
| Go version | |
| OS / architecture | |
| CPU / RAM | |
| Storage | |
| Command | |
| Fixture size | |
| ns/op | |
| B/op | |
| allocs/op | |
| Repetitions / variance | |
| Known exclusions | |

No benchmark values are published in this document because no measurement run has yet been collected and reviewed.
