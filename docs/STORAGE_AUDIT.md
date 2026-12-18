# Storage audit — implementation baseline

**Audit baseline:** main commit 12cf49378fe2cbe42f538eff2895f5f528484a60 (2026-12-18). This document records source-code facts and the available test evidence. It does not claim direct inspection of a user's laptop directory or live Cloudflare rows.

## Executive finding

PER stores more than the current application state. It stores a versioned causal history, content-addressed records, delivery envelopes, commit manifests, retention markers, indexes, and Outbox delivery state. The extra bytes are partly the cost of these additional guarantees and partly implementation overhead.

Two concrete growth sources are visible in the current code:

1. The Record is stored as its own CID block and is also embedded in the serialized Outbox envelope.
2. Outbox claim, retry, and acknowledgement each serialize a new immutable state block. The state pointer moves forward, but the old state blocks remain pinned.

The current IPFSStore writes a pin marker for every block. No unpin/garbage-collection lifecycle is implemented. Therefore retained storage can grow even after Outbox messages are acknowledged.

## What one entity transition stores

| Item | Key / representation | Purpose |
|---|---|---|
| Record block | /ipfs/blocks/<ContentCID> | Identity, full memory snapshot, causal evidence |
| Outbox envelope | /ipfs/blocks/<OutboxCID> | Durable delivery payload; currently contains another serialized Record |
| Commit manifest | /ipfs/blocks/<CommitCID> | RootCID, version, previous commit, Record/Outbox CIDs, optional cognition/AOS refs |
| Pin marker | /ipfs/pins/<CID> | Retention of immutable blocks |
| Message index | /per/outbox/id/<message-key> | Stable transition-message deduplication |
| Entity head | /per/entities/<root-key>/head | Mutable pointer to latest CommitCID |
| Root index | /per/entities/roots | Locally known RootCIDs |
| Optional blocks | CID blocks | Cognitive belief/inference and AOS definition content |

Outbox delivery state is separate from the entity transition. A lease, retry, or ack writes a new serialized state block and updates /per/outbox/state/<message-key> to its CID. Older state blocks are retained under the current pin policy.

## Storage modes

| Mode | Commit authority | Second copy | Important limitation |
|---|---|---|---|
| Pebble | Local Pebble | None | One process per path |
| Cloudflare | Cloudflare SQLite Durable Object | None | One namespace is one transaction domain |
| Mirror | Cloudflare | Local Pebble | Remote commit and local replica are not one distributed transaction |

The entity/block store and DHT store have independent selectors. Both default to Pebble. Cloudflare credentials alone do not change the default. In mirror mode Cloudflare commits first; if Pebble replication then fails, the remote transition may already be committed and must be recovered before retrying.

The Cloudflare Worker stores generic key/value entries. It does not execute Go, libp2p, Bitswap, Kademlia, or entity authority logic.

## Measured evidence and its limits

The preliminary one-iteration smoke benchmark recorded:

| Metric | Atomic JSON snapshot | PER CID/Pebble |
|---|---:|---:|
| Time/op | 8.81 ms | 9.51 ms |
| Retained file length/op | 99 B | 138,076 B |
| Go heap B/op | 74,816 | 1,209,200 |
| Go allocs/op | 792 | 9,670 |

Environment recorded for that smoke run: Linux amd64, Intel Xeon 6975P-C, Go 1.26.0. The workload applies 33 logical updates.

Interpretation:
- Retained file length is the sum of regular file sizes after the store closes. It is not filesystem allocated blocks, physical device writes, or write amplification.
- Go B/op and allocs/op are heap allocation metrics, not persistent bytes.
- The conventional arm retains only its final atomic snapshot. PER retains causal history and the Outbox structure. This is not a like-for-like storage encoding comparison.
- A single iteration is not statistically reliable. The 30-sample campaign completed on 2026-12-18; its raw CI output and limitations are recorded below.

The 138,076 bytes are an experimental Pebble directory measurement, not a measurement of the user's laptop store or Cloudflare account.

## Efficiency questions still unanswered

The repository does not yet provide a complete per-category accounting of logical bytes, key/value bytes, filesystem allocated bytes, or physical writes. It also does not quantify long-run growth under large Records, cognition/AOS attachments, and repeated lease/retry churn.

The next audit measurements should separate:
1. Record payload bytes.
2. The duplicated Record payload inside the Outbox envelope.
3. Commit manifest bytes.
4. Pin and index key/value bytes.
5. Outbox state-block bytes by claim/retry/ack.
6. Pebble retained file length and filesystem allocated bytes.
7. Cloudflare request count, SQL rows/bytes and quota consumption.
8. Mirror remote/local divergence and repair state.
9. Recovery latency as history length grows.

## Claims that are supported

- The native store uses Pebble with synchronous write options.
- Content blocks are CIDv1/raw/SHA-256 addressed and verified on read.
- A transition's Record, Outbox envelope, commit manifest, pins, indexes and head are committed in one datastore batch.
- The Record is duplicated inside the Outbox envelope in the current implementation.
- Outbox state changes create additional immutable blocks.
- Pins are written for blocks and there is no implemented block GC lifecycle.
- Local two-process Bitswap/DHT retrieval was demonstrated on one laptop; this is not cross-machine WAN proof.
- Cloudflare live mirror recovery was tested through the configured workflow, but that does not prove global IPFS reachability.

## Claims not supported yet

- PER is more storage-efficient than snapshots.
- PER has lower write amplification or lower recovery latency.
- 138,076 bytes is the fixed cost of every entity or transition.
- Cloudflare and Pebble remain perfectly synchronized after every possible failure.
- The current local node is configured for Cloudflare or mirror merely because credentials exist.
- PER has power-loss, arbitrary crash, media-corruption, global consensus, or multi-node failover guarantees.

## English summary

PER retains causal history and delivery state, not just the latest application snapshot. The current code duplicates the Record inside the Outbox envelope, writes immutable state blocks for lease/retry/ack changes, and pins blocks without a garbage-collection lifecycle. The completed repeated benchmark measures retained file length for 33 updates per sample, not physical write amplification. More granular measurements are required before deciding which costs are necessary and which are avoidable.


## Repeated persistence campaign — 2026-12-18

**Run:** GitHub Actions workflow `Runtime benchmark baseline`, job `155167274372`, on research branch `research/persistence-30-sample-campaign`, benchmark source commit `4c1ca36111edebec7f4c362986652bd1d1845e72`. Environment: Linux amd64, Intel Xeon 6973P-C, Go 1.26.0. Command:

```sh
go test ./runtime -run '^$' -bench '^BenchmarkPersistenceRecoveryArms$' -benchmem -count=30 -benchtime=30x
```

Each reported sample is the mean of 30 benchmark operations; there are 30 samples per arm.

| Metric | Conventional atomic snapshot | PER content-addressed commits |
|---|---:|---:|
| Median time/sample | 31.18 ms | 21.98 ms |
| Range time/sample | 29.09–190.69 ms | 20.90–23.99 ms |
| Median retained file length | 99 B | 138,568 B |
| Median Go heap allocated | 62,739 B | 1,061,463 B |
| Median allocations | 721 | 8,004 |

The conventional timing distribution contains one large outlier (190.69 ms); its mean is therefore misleading. The median is the more robust central summary here. PER's median time was about 29.5% lower in this CI workload, but this does not establish a general speed advantage or predict performance on the user's laptop.

The retained-file-length ratio is approximately 1,400:1. This is not a like-for-like storage comparison: the control repeatedly replaces one final JSON checkpoint, while PER retains causal Records, Outbox envelopes, commit manifests, indexes and pins. The campaign therefore measures the cost of the current implementation and the selected semantics together; it does not isolate avoidable overhead from the cost of retaining history.

Important scope correction: despite the benchmark's historical name, the timed benchmark measures fresh-store/checkpoint setup, 33 durable updates and close. It does **not** time a subsequent `RecoverEntity` operation. Recovery correctness is covered by separate functional tests; recovery latency remains unmeasured.

These values are retained file lengths and Go heap allocation metrics. They are not physical filesystem allocation, device writes, WAL write amplification, Cloudflare SQL usage, or the size of the user's live laptop store.
