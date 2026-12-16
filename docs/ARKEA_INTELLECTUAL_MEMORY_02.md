# ARKEA Intellectual Memory 0.2 — Observation Accumulation

## Status

Architecture proposal for the next ARKEA persistence increment. This document does not claim that the behavior described here is implemented. It is intentionally isolated on `research/arkea-observation-memory`, based on the verified ARKEA + ACIP stack at `a28380937ccebd279c7f047bda0374f227d639d5`.

## Problem

The current `PERIntellectualMemory.CommitReassessment` accepts only a reassessment whose `Changed` flag is true. This prevents a new observation from being committed when it does not immediately alter the current composition hypothesis.

That restriction avoids meaningless hypothesis revisions, but it also loses potentially useful knowledge. An observation can be valid and relevant without being sufficient to change a hypothesis. Later observations may combine with it and produce a meaningful reassessment.

The memory model must therefore distinguish:

1. **Observation received** — a provenance-bearing fact has entered the intellectual context.
2. **Observation assessed** — the fact has been considered under a specific hypothesis and evaluation context.
3. **Hypothesis revised** — the evaluated hypothesis actually changes.
4. **Evidence authenticated** — a trusted external or local mechanism has established the source/authority of evidence. This is not implied by storage, CID integrity, or ARKEA's structural checks.

These are separate events and must not be collapsed into one status.

## Required semantics

### 1. Append observations independently of hypothesis changes

Introduce a committed observation event for a registered hypothesis. The event must retain:

- abstraction RootCID and hypothesis ID;
- immutable observation facts, including Zyrion value and evidence references;
- event identity, timestamp, predecessor event ID/CID;
- the hypothesis revision against which the observation was first received;
- explicit provenance supplied by the observation, without upgrading its trust level.

Recording an observation must not silently revise, approve, or strengthen the hypothesis.

### 2. Maintain an accumulated observation context

On recovery, ARKEA must reconstruct all observations that have been recorded but have not yet been incorporated into a committed hypothesis reassessment.

A later reassessment must evaluate the current hypothesis against the accumulated unconsumed observations, not only the most recent batch. This is essential for combinations where no individual observation changes the hypothesis but multiple observations together do.

The accumulated context must be bounded. The implementation must define limits for:
- observations per event;
- pending observations per hypothesis;
- total pending encoded bytes;
- total events and replay work.

When a limit is reached, the operation must fail explicitly. It must not silently discard observations.

### 3. Separate observation identity from hypothesis revision

An observation event must not increment the semantic hypothesis revision. The event stream sequence and the hypothesis revision are different counters.

The implementation should expose:
- a monotonically increasing event sequence / event chain position;
- a hypothesis revision number that increments only when the hypothesis changes;
- observation event IDs/CIDs;
- the last observation event incorporated by each hypothesis revision.

This prevents a no-change observation from masquerading as a new hypothesis version.

### 4. Reassessment and consumption

Reassessment must be deterministic and replayable.

When a reassessment changes the hypothesis:
- it must include the exact accumulated observation set being consumed;
- it must identify the last observation event incorporated;
- it must be recomputed during recovery;
- it must increment the hypothesis revision exactly once;
- it must leave later observations pending.

When a reassessment does not change the hypothesis:
- the observation event remains committed;
- no hypothesis revision is created;
- the observations remain available for future combined evaluation unless an explicit, auditable disposition marks them as evaluated but not consumed.

Do not silently mark evidence as irrelevant or discard it merely because one evaluation produced no change.

### 5. Atomicity and PER authority

Every event block is written content-addressably first, but it becomes committed intellectual state only when its new head is accepted through `Entity.RequestTransition` with the configured actor and capability.

If the PER transition fails, the newly written block remains unreachable from the committed head and is not part of recovered state.

External MCP clients must not gain a write path or the ability to grant themselves authority. The observation-recording API remains a trusted host-side Go API unless a separately reviewed authorization design is introduced.

## Recovery invariants

Recovery must reject:
- a broken global event chain;
- invalid CIDs or event digests;
- mismatched RootCID or hypothesis ID;
- duplicated or reordered observation sequence identifiers;
- a hypothesis revision that consumes observations not present earlier in the event stream;
- a revision that omits observations declared consumed;
- a non-deterministic reassessment result;
- invalid event counts, oversized payloads, or resource-limit violations.

Recovery must reproduce the same:
- latest hypothesis per hypothesis ID;
- hypothesis revision number;
- pending observation set;
- consumed observation boundary;
- complete chronological event history.

## Compatibility and migration

The existing `arkea.intellectual.memory.v1` state stores a single event head/count and supports `hypothesis.created` and `hypothesis.revised`.

The next implementation must not reinterpret old events. Prefer a versioned manifest upgrade that can read v1 history unchanged and append v2-compatible event types, or introduce an explicit migration event. Migration must preserve existing CIDs and history; it must never rewrite old immutable blocks.

Before coding, verify the runtime's transition/snapshot semantics and ensure that the manifest can be upgraded without invalidating PER recovery.

## API shape under consideration

Names are provisional; the contract matters more than the names:

- `RecordObservations(ctx, hypothesisID, observations, expectedPERVersion, now)`
- `PendingObservations(ctx, hypothesisID)`
- `ReassessPending(ctx, hypothesisID, expectedPERVersion, now)`
- `CommitReassessment(...)` remains restricted to a deterministic result over the exact pending context.

The API should avoid accepting caller-supplied "consumed" flags or caller-supplied current hypothesis versions as authority. The memory adapter derives the committed state from its validated event history and checks the expected PER version to prevent stale writes.

## Tests required before claiming completion

1. A single observation is committed even when it does not change the hypothesis.
2. Restart/recovery preserves that pending observation.
3. A second observation is accumulated with the first.
4. Combined observations can change the hypothesis when neither did so alone.
5. A changed reassessment consumes exactly the recorded observation prefix.
6. Observations appended after that prefix remain pending.
7. No-change reassessment does not increment hypothesis revision.
8. Duplicate recording is deterministic and idempotent under an explicit event/observation identity policy.
9. Stale PER versions and unauthorized actors cannot append observations.
10. Forged observation IDs, CIDs, event links, consumed boundaries, or reassessment payloads are rejected.
11. Resource bounds fail closed without changing committed state.
12. Existing v1 history remains readable after the manifest-version migration.

## Non-goals

This increment does not:
- establish that evidence is true or authentic;
- perform experiments or select sensors;
- add automatic replication between PER nodes;
- resolve distributed forks or consensus;
- expose MCP write tools;
- create a general-purpose intellectual graph;
- infer arbitrary rules or claim general intelligence.

## Acceptance criterion

A new process must recover the abstraction's committed observation history, distinguish pending observations from committed hypothesis revisions, combine pending observations deterministically, and continue legitimate intellectual evolution only through PER-authorized transitions—without changing the abstraction's identity or inventing authority.
