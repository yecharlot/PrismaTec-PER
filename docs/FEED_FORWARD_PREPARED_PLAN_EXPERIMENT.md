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

## Decision gate

Do not move this design into production based solely on a lower repeated-evaluation cost. Before production consideration:
1. Require identical result digests against the reference on amd64 and arm64.
2. Measure preparation cost, repeated evaluation cost, and break-even call count.
3. Test snapshot immutability, input validation, overflow, topology, and concurrency expectations.
4. Define a production ownership/API boundary that does not expose mutable model slices or cached plans.
5. Preserve validation and digest verification at ingestion/revision boundaries; do not trust caller-provided cached digests.
6. Keep all persisted outcomes immutable and commit them only through RequestTransition with the required capability.

No production evaluator, model cache, inference endpoint, or persistence behavior is introduced by this experiment.
