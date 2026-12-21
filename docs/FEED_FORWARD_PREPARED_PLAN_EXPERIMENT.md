# Feed-Forward prepared-plan experiment

Status: test-only comparison branch; not a production runtime capability.

## Question

Measure whether repeated inference can avoid rebuilding graph indexes and revalidating an unchanged model on every call, without weakening the model integrity boundary.

## Design under test

The experiment-only preparation function:
1. Takes an owned copy of the model's node, synapse, and evidence slices.
2. Recomputes and verifies the content digest on that owned snapshot.
3. Runs the complete Feed-Forward v2 graph validator and obtains its deterministic topological plan.
4. Builds private node indexes, topological indexes, sorted incoming-edge ranges, and sorted input/output indexes.
5. Returns a value whose internal slices/maps are not exposed through the test API.

Each prepared evaluation still validates the exact input ID set, finite values and input range; canonicalizes inputs; computes the input digest; performs Neumaier accumulation and per-node canonicalization; and computes the same result digest as the reference evaluator.

The prepared evaluator is deliberately in a _test.go file. It does not alter production code, v1, integrate-and-fire, PER persistence, ARKEA, or LispAI.

## Safety properties exercised

- Preparation rejects an invalid model digest or invalid graph.
- Prepared result digest must equal the reference evaluator's digest.
- Mutating the caller's model slices after preparation must not alter prepared results.
- Missing, unknown, NaN, infinite, and out-of-range inputs remain rejected.
- The owned snapshot prevents aliasing with caller-owned slices; this is not a general concurrency guarantee for arbitrary future APIs.

## Benchmark method

The CI runs baseline and prepared benchmarks on native amd64 and arm64 for the same synthetic graph sizes:
- 16 nodes / 28 synapses;
- 512 nodes / 8,192 synapses;
- 4,096 nodes / 65,536 synapses.

Model construction and preparation occur before the benchmark timer. The prepared benchmark measures repeated evaluation after the one-time preparation cost. Compare ns/op, B/op, and allocs/op; also account for preparation cost and the number of evaluations needed to amortize it. A one-shot CI benchmark is indicative only and is not a statistically stable performance claim.

## CI measurements (commit cd63df6)

The following are one-shot native GitHub Actions measurements (`-benchtime=1x`). They are useful for identifying the scale of the effect, not for claiming stable latency. Times are ns/op; memory is B/op; allocations are allocs/op.

| Architecture | Graph | Reference ns / B / allocs | Prepared ns / B / allocs | Prepare ns / B / allocs | Approx. break-even |
|---|---:|---:|---:|---:|---:|
| amd64 | small | 68,018 / 37,280 / 278 | 7,686 / 936 / 11 | 36,441 / 28,496 / 139 | 1 evaluation |
| amd64 | medium | 6,073,110 / 3,799,544 / 13,784 | 65,959 / 6,640 / 22 | 8,187,097 / 6,409,288 / 13,786 | 2 evaluations |
| amd64 | maximum | 61,245,207 / 29,446,576 / 108,837 | 2,233,688 / 35,312 / 22 | 61,247,059 / 33,541,072 / 108,801 | 2 evaluations |
| arm64 | small | 75,940 / 37,600 / 280 | 11,511 / 936 / 11 | 44,653 / 28,496 / 139 | 1 evaluation |
| arm64 | medium | 8,093,091 / 3,799,528 / 13,783 | 88,354 / 5,424 / 13 | 9,294,579 / 6,409,288 / 13,786 | 2 evaluations |
| arm64 | maximum | 69,736,062 / 29,447,680 / 108,845 | 2,310,293 / 35,312 / 22 | 65,895,884 / 33,540,552 / 108,799 | 1 evaluation |

Break-even is estimated as `ceil(prepare_ns / (reference_ns - prepared_ns))`, where the denominator is positive. It is an arithmetic estimate from one-shot measurements, not a production workload guarantee. The key result is that preparation costs approximately one full reference evaluation for medium/maximum graphs, while subsequent prepared evaluations are much cheaper in these synthetic cases.

The separate allocation profiles on both architectures sampled approximately 28.09 MB in the reference evaluator versus approximately 42.5 KB in the prepared evaluator at maximum graph size. These are profile samples (not the unprofiled benchmark's B/op) and must not be added to the benchmark table. The unprofiled maximum-graph prepared evaluator used 35,312 B/op and 22 allocs/op on both architectures.

The CI workflow, including repeated full tests, race detection, Kubo/Helia interoperability, and static VPS builds, passed on this commit. Digest equivalence and snapshot-isolation tests passed on both architectures. These results support keeping preparation as a promising optimization candidate, but do not justify a production API or cache yet.

## Decision gate

Do not move this design into production based solely on a lower repeated-evaluation cost. Before production consideration:
1. Require identical result digests against the reference on amd64 and arm64.
2. Measure preparation cost, repeated evaluation cost, and break-even call count.
3. Test snapshot immutability, input validation, overflow, topology, and concurrency expectations.
4. Define a production ownership/API boundary that does not expose mutable model slices or cached plans.
5. Preserve validation and digest verification at ingestion/revision boundaries; do not trust caller-provided cached digests.
6. Keep all persisted outcomes immutable and commit them only through RequestTransition with the required capability.

No production evaluator, model cache, inference endpoint, or persistence behavior is introduced by this experiment.
