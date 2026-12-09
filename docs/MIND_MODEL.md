# Mind — cognitive coordination in PER

## Purpose

Mind coordinates the cognitive pass of a persistent organism. It is not an LLM agent, authority service, or mutation path. Its current Go reference implementation is a pure coordinator over immutable snapshots, typed PrismaTec-Core beliefs, and the PER Zyrion rule evaluator.

## Implemented contract

`runtime.EvaluateMind` performs:

1. **Observe:** receives a caller-supplied set of typed `CoreBelief` observations. Every belief is validated and must carry the same stable `RootCID`.
2. **Adapt:** converts Core's epistemic profile explicitly: Negated (0) → PER Zyrion False (0), Unknown (1) → Indeterminate (2), Affirmed (2) → True (1). The source belief is not rewritten.
3. **Combine:** folds the observations using PER Zyrion's strong-Kleene AND. A known False is decisive; insufficient evidence remains Indeterminate.
4. **Resolve:** when the aggregate is Indeterminate and a level evaluator is explicitly supplied, invokes the bounded self-similar Zyrion resolver. Each level receives the prior Indeterminate result and accumulated evidence references. Exhaustion retains 2.
5. **Evaluate:** only after the belief gate resolves True, evaluates the supplied domain rules against the immutable snapshot.
6. **Propose:** emits typed `MindActionRequest` values only for rules that evaluate True and provide a proposal. Each request carries RootCID, observed version, rule ID, target path, proposed value, and evidence CIDs.

The result preserves the aggregate ternary value, disposition, fractal trace, rule results, and proposed actions. Evidence CID ordering is deterministic.

## Persistent cognitive commits

The runtime now supports an optional `CognitiveRecord` attached to the same `Record` that contains the next entity snapshot and causal evidence. When present, the cognitive record includes:

- The validated Core beliefs, each scoped to the same RootCID.
- The belief gate and final Zyrion value.
- The bounded fractal resolution trace.
- Evaluated rules, all Mind proposals, and the exact accepted proposal.
- The immutable evidence CIDs referenced by the beliefs.

`NewCognitiveRecord` snapshots this material. To attach it to an accepted transition, the Gene operation must implement `MindProposalOperation` and return the exact proposal it implements. `RequestTransition` checks RootCID, transition ID, observed version, and proposal equality before execution. The normal actor authentication, capability, version, invariant, and atomic persistence checks still apply.

Each Core belief and the Mind inference has its own CIDv1 content block, and the `CognitiveRecord` stores those CIDs as explicit DAG edges. The IPFS/Pebble commit path stages the belief blocks, inference block, enclosing entity record, outbox envelope, and commit manifest in the same atomic datastore batch. It also verifies every referenced observation-evidence block before moving the entity head. Recovery rechecks the belief and inference blocks against their canonical payloads. Recovery validates the cognitive structure and loads the same immutable record; it does not reconstruct or invent missing evidence.

This is the first persistent cognitive commit contract, not yet a complete autonomous cognition subsystem. It does not schedule Gene observations, generate evidence by itself, provide a rule registry/versioning system, or make fractal evaluation autonomous. Those remain explicit later phases.

## LISPAI → Mind → Gene bridge

`runtime.PrepareLispGenePlan` is the first integrated path from the original AlsetOS symbolic forms into the persistent cognitive lifecycle:

1. Parse and evaluate one LispAI form against a single immutable entity snapshot. `recordar` and `borrar` remain typed proposals; `leer` reads only committed snapshot memory.
2. Require exactly one effect proposal per plan. A sequence containing multiple effects is rejected rather than partially committed.
3. Run Mind/Zyrion over Core beliefs and the caller-supplied versioned domain rules. The True rule proposal must match the LispAI key and canonical value (or an empty value for deletion).
4. Build a `CognitiveRecord` and a `LispGeneOperation` implementing `MindProposalOperation`.
5. Submit the resulting request through `Entity.RequestTransition`. Authentication, authority, capability, expected version, invariants, atomic persistence, and outbox checks remain mandatory.

The Gene adapter has no entity, persistence, or network handle. It can only modify the isolated `MutableState` draft. A stale plan fails the normal expected-version check. An unapproved, ambiguous, multi-effect, or mismatched proposal is rejected.

## Pulse after committed evolution

`runtime.Pulse` restores the identity-directed communication unit from PrismaTec-Core: target, type, data, metadata, source, timestamp, and a local monotonic sequence. `PulseHub` supports all-target and exact-target subscriptions, a bounded recent log, defensive copies, bounded payloads, and deduplication by stable pulse ID. The existing authenticated entity-head event is adapted into a Pulse after the outbox replicator has completed its downstream replication. Local delivery does not depend on network availability; a peer's relayed head event is also adapted to a Pulse. The payload contains only RootCID, committed version, commit locator, and evidence hash; it carries no entity state and grants no authority. Consumers use EntitySync and custody authorization to retrieve and validate the DAG. The `Pulses()` stream is bounded and advisory; `PulseHub().Recent()` and the durable entity DAG provide local inspection and reconciliation.

## Authority and mutation boundary

An `MindActionRequest` is a proposal, not a capability, authorization credential, or executable operation. Mind cannot authenticate an actor, grant authority, call Gene, change the snapshot, write an entity, or persist a belief. The consumer must independently map an accepted proposal to a `TransitionRequest` with a real actor, capability, operation, and expected version. `Entity.RequestTransition()` remains the only commit path.

A resolved True is not permission to act. Policy, actor authentication, capability checks, invariants, persistence, and the outbox commit remain mandatory.

## Current limitations — not yet claimed as complete

- Observations are supplied to Mind by its caller; an autonomous Gene/probe observation scheduler is not yet wired.
- The first LISPAI→Mind→Gene bridge handles one memory proposal per transition. Quote/macros, AOS organism declarations, full reactive UI forms, and a versioned language/module registry remain pending.
- Pulse now has local identity-targeted dispatch and bounded history, and maps authenticated entity-head notifications into that contract. Durable remote inbox/acknowledgement, arbitrary application pulse transport, and Alset-JS UI-node addressing remain pending.
- Beliefs and inference outputs can now be persisted as a `CognitiveRecord` inside the immutable entity commit DAG. `Entity.CognitiveHistory()` exposes defensive copies, and `RecoverEntity` restores that history after restart.
- There is no versioned native inference ruleset registry, inference closure, or conflict/retraction engine yet. The current inference record is a reproducible record of the supplied rule evaluation, not a full proof engine.
- The accepted Gene transition is causally linked to its exact Mind proposal and persisted with it. A richer typed execution-result model, including external side effects and compensation semantics, remains pending.
- The fractal level evaluator is injected by the caller. PER provides bounded coordination and traceability, not an invented source of new evidence.

## Acceptance tests

The tests verify same-RootCID enforcement, Core-to-PER semantic adaptation, False stop behavior, Indeterminate fractal activation and sink retention, True-gated rule evaluation, expected-version/evidence propagation, and the absence of direct snapshot mutation.
