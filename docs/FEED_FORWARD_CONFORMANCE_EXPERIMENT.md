# Feed-Forward v2 numeric conformance experiment

Status: experimental test harness in PR #113; not a production runtime capability.

## Purpose

Exercise the proposed numeric rules without exposing an inference API or changing the persistent runtime. The reference evaluator lives only in `runtime/feed_forward_conformance_test.go`. It is compiled by Go's test tool and is not included in production binaries.

The experiment is isolated from:
- `ComputationalModel` v1 and its historical digests;
- the temporal integrate-and-fire execution engine;
- PER transition/persistence state;
- ARKEA and LispAI authority, proposal, or learning paths.

## Rules exercised

- Exact input ID set; reject missing, unknown, NaN, infinite, and values outside [-1e6, +1e6].
- Canonicalize numeric values to 12 significant digits and normalize negative zero.
- Stable sigmoid branches, `math.Tanh`, ReLU, and identity.
- Sort incoming edges by source node ID and then synapse ID.
- Neumaier compensated float64 accumulation.
- Reject non-finite or absolute weighted/output values above 1e12.
- Canonicalize each evaluated node before feeding the next topological level.
- Digest binds model digest, profile, numeric algorithm, canonical input digest, and sorted outputs.

## Frozen reference vector

Model: two inputs -> sigmoid hidden node -> tanh output node.

Inputs:
- `input-a = 1.25`
- `input-b = -0.75`

Expected canonical output:
- `output = 0.425718701264`

Expected result digest:
- `a7eb3186d674021e9a0931e49a725414b5d5f26d9fb2c1fd17b96bd8e3491cf8`

This exact digest is a cross-architecture gate: any change on amd64 or arm64 fails the same golden test. It is not evidence of all possible vectors being portable; the wider activation and numeric vector suite remains necessary.

## Benchmark shapes

The native-architecture workflow runs each benchmark once with allocation reporting:

| Profile | Nodes | Synapses | Topological depth |
|---|---:|---:|---:|
| Small | 16 | 28 | 3 |
| Medium | 512 | 8,192 | 34 |
| Maximum | 4,096 | 65,536 | 256 |

The maximum graph uses the proposed schema ceilings exactly (69,632 total nodes plus synapses). These are synthetic bounded DAGs with all nodes on an input-to-output path. Benchmarks report elapsed time, bytes allocated, and allocation count; they do not establish suitability on low-memory phones or low-power VPS hardware.


## Hosted CI measurements (2026-12-21)

One-shot benchmark results on native GitHub Actions runners (Go 1.26.0; timings are indicative, not statistically stable):

| Profile | amd64 time | amd64 allocated | amd64 allocs | arm64 time | arm64 allocated | arm64 allocs |
|---|---:|---:|---:|---:|---:|---:|
| Small | 69.6 us | 37.3 KB | 278 | 78.7 us | 37.4 KB | 279 |
| Medium | 7.77 ms | 3.80 MB | 13,780 | 8.34 ms | 5.90 MB | 13,793 |
| Maximum | 66.1 ms | 29.45 MB | 108,850 | 79.3 ms | 29.45 MB | 108,848 |

The maximum-graph allocation profile was collected separately with `-memprofilerate=1`; its reported allocation volume is profiler-instrumented and must not be compared directly with the unprofiled benchmark `B/op`. The focused profile on both architectures attributed the largest sampled allocation sites to `bytes.growSlice` (~16 MB), `ValidateFeedForwardModelV2` (~15.3 MB), JSON marshaling (~5 MB), the evaluator body (~4.7 MB), and model digest construction (~3.8 MB). These figures overlap through cumulative call stacks and are not additive.

The measurements show deterministic test completion and similar maximum-graph allocation volume across architectures, but do **not** establish production suitability. The validator builds several bounded graph indexes/queues and the digest path copies and serializes model slices. The current evaluator recomputes validation and digest for each call; this is safe for a mutable, slice-backed test value but costly. A future production design must not cache a plan against caller-mutable slices. It should first define an immutable validated-model ownership boundary (or make an owned canonical copy), then benchmark plan reuse and revalidation costs separately. No optimization to the production validator is implied by this experiment.

## Commands

```sh
go test ./... -count=3
go test -race ./...
go test ./runtime -run=^$ -bench=^BenchmarkFeedForwardConformance -benchmem -benchtime=1x
```

The native workflow executes the full suite and race detector on amd64 and arm64, then runs the three benchmarks on each architecture.

## Decision gate

Do not promote the test-only evaluator into production until:
1. The exact golden digest and the complete test suite pass on both native architectures.
2. Benchmark time and memory are recorded and judged against modest hardware, not only hosted CI.
3. Boundary, overflow, ordering, topology, and activation vectors are complete.
4. Any observed cross-architecture divergence is fixed by changing the algorithm contract, not by loosening tolerances after the fact.

No result is persisted. Any later production integration must produce an immutable result and commit it only through `RequestTransition` with the required capability. This experiment does not authorize such integration.
