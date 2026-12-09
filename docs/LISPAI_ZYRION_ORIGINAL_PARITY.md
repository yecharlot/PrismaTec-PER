# LispAI and Zyrion — Original Capability Parity

## Purpose

This document is the compatibility inventory for bringing the LispAI and Zyrion capabilities found in the original AlsetOS and Alset-LISPAI-Runtime repositories into PrismaTec PER.

The objective is semantic and behavioral continuity, not a source-code transplant. PER remains the authority-bearing persistent-entity runtime. Original Studio, browser, UI, REST, and deployment facilities are adapters or consumers; they must not become implicit host powers inside the PER interpreter.

## Source repositories inspected

- `yecharlot/AlsetOS`: `lispai/lispai.go`, `lispai/evaluador.go`, `lispai/aos_parse.go`, `zyrion/zyrion.go`, `internal/ats001/zyrion/zyrion.go`, `mind/mind.go`, `declarativo/aos.go`, `declarativo/manifest.go`, and their tests/documentation.
- `yecharlot/Alset-LISPAI-Runtime`: `README.md`, `MANUAL.es.md`, `docs/LISPAI_FORMS.md`, `docs/ALSETSTATE_LISPAI.es.md`, `docs/MININODE.md`, and `docs/AGENTS_REST_PULSE.md`.

The second repository is primarily Alset Studio and its app/UI runtime. Its documented LispAI forms are part of the compatibility target, but their UI and browser effects belong behind explicit PER adapters.

### PrismaTec-Core — cognitive runtime and authority boundary

yecharlot/PrismaTec-Core is a separate source of semantics and must not be treated as another spelling of AlsetOS. Its implementation establishes:

- runtime/mind: Observation → Belief → Evaluate → ActionRequest → RecordResult. Mind observes and proposes; it does not authorize or execute.
- runtime/zyrion: evidence-backed ternary beliefs and versioned rule sets. Core's value profile is 0=Negated, 1=Unknown, 2=Affirmed; it also defines a separate Safety domain (OK, Escalate, Block).
- runtime/mind/bridge: maps Mind proposals to Core policy evaluation and only then to memory/execution; denied actions are recorded as denied.
- core/organism: persistent organism identity and RootCID, working/episodic/semantic memory, capabilities, policy, runtime, provenance, placement/epoch and monotonic sequence.
- core/pulse: asynchronous identity-directed pulses with target, type, data, metadata, source and sequence.

**Critical semantic incompatibility:** AlsetOS/PER's current Zyrion profile is 0=False, 1=True, 2=Indeterminate, while PrismaTec-Core's epistemic profile is 0=Negated, 1=Unknown, 2=Affirmed. These numeric values are not interchangeable. PER must preserve the current canonical AlsetOS profile and add an explicit, named, tested Core-belief adapter (Negated→False, Unknown→Indeterminate, Affirmed→True). Core's Safety must remain orthogonal and must never be collapsed into epistemic 2.

Mind's cognitive pipeline must also be preserved: observations and evidence create beliefs; versioned rules evaluate those beliefs; Mind proposes or abstains; the PER policy/transition boundary authorizes or rejects; Gene/execution performs only an accepted operation; the result is recorded with provenance. Optional model providers remain annotations/proposals, never sources of authority.

### PrismaTec — native reasoning and self-model lineage

yecharlot/PrismaTec/docs/INFERENCE_PRIMITIVE_ANALYSIS.md records the earlier PrismaTec reasoning design and its implementation/gap assessment. It describes a native symbolic reasoning layer inside Mind, not a Lisp evaluator:

- Structured subject–relation–object facts (ternaryFact) with ternary confidence.
- Relation vocabulary including es, es_un, implica, parte_de, tiene, no_es, requiere, causa, genera, and usa.
- Deduction/closure and conflict handling (deduceAll), with facts also extracted from episodic memory.
- A proposed first-class InferenceRecord carrying premises, rule, conclusion, evidence CIDs, ruleset version, timestamps and organism identity.
- An operational self-model derived from capability, requirements, resource availability and policy; puede_ejecutar is a conclusion, not an authorization.
- Re-evaluation/retraction when evidence changes, plus assert, infer, ask, explain and retract interfaces.

The same analysis explicitly identifies gaps at that point: facts/inferences not yet first-class persistent objects, incomplete provenance and validity, no evidence-change invalidation, and no complete app-facing self-model API. These are compatibility requirements to assess and implement—not features to claim as already present in PER or in the current Core branch.

PER's future native reasoning layer must therefore include a versioned evidence/fact graph and reproducible inference records, linked to memory CIDs and RootCID lineage. It must keep epistemic conclusions separate from policy authorization.

### Alset interaction lineage — persistent address spaces and Pulse

yecharlot/Alset-JS-Runtime defines Alset as more than UI widgets:

- Persistent Identity Nodes (PINs) remain registered under stable keys.
- An Interactive Address Space resolves pulses to the addressed identity.
- Localized resonance updates the addressed node rather than recreating the whole tree.
- alsetState tracks granular dependencies; a deterministic scheduler batches recomposition.
- AIP pulses carry target, type, data, and meta; live mutability is governed and must not be treated as unrestricted code execution.

PER must preserve the identity-directed interaction model through adapters: entity/runtime identity and UI PIN identity remain distinct but linkable; Pulse delivery is targeted and observable; UI surfaces and reactive state are adapters or versioned projections of the persistent entity, not replacements for its identity or memory.

### Source boundary

The current public PrismaTec repository contains the inference analysis document; that document describes the earlier reasoning implementation and its gaps. The PrismaTec-Core source tree separately contains the Go Mind/Zyrion/Policy/organism implementation described above. Do not infer that every earlier PrismaTec prototype function is present in the current Core repository, or that a documented capability is already implemented in PER. Keep four statuses separate: **vision**, **documented contract**, **source implementation**, and **verified PER behavior**.

## LispAI compatibility inventory

### Original AlsetOS Go interpreter

The original evaluator implements these forms and behaviors:

| Capability | Original form | PER target |
|---|---|---|
| Write organism memory | `(recordar key value)` | Typed memory proposal; accepted only through PER transition rules |
| Delete memory entry | `(borrar key)` | Typed deletion proposal; no direct map mutation |
| Read memory entry | `(leer key)` | Read-only entity context |
| Compare values | `(igual a b)` | Pure equality returning a Zyrion-compatible result |
| Conditional execution | `(si condition action)` | Pure control form; only the selected branch is evaluated |
| Sequential execution | `(secuencia ...)` | Ordered evaluation with explicit effect accumulation |
| Parse symbolic forms | S-expressions | Bounded reader/printer with stable canonical representation |

The original `LISPAI-AOS` reader/compiler additionally handles top-level forms for organism declarations (`orge`), kind, description, capabilities, goals, provides/requires contracts, initial state, rules, UI/surface declarations, deployment targets, and Gene/Mind/Pulse metadata. Rules support conditions `eq`, `ne`, `gt`, `gte`, `lt`, `lte`, `exists`, and `missing`; all conditions in a rule are combined conjunctively. A rule can define a distinct value for an indeterminate outcome.

These declaration/compiler capabilities must be represented as versioned LispAI modules or typed PER manifests. They must not mutate a live entity merely because a source form was parsed.

### Alset-LISPAI-Runtime documented forms

The Studio/runtime documentation describes the following additional forms:

- UI tree and layout: `ui`, `column`, `row`, `text`, `button`, `card`, `input`, `spacer`, `badge`, `metric`, `list`, `table`, `nav`, `hero`.
- REST and authentication adapters: `api`, `api-post`, `login-token`, `auth-gate`, `role-badge`.
- State and bindings: `def`, `set!`, `get-state`, `set-state`, `incf-state`, `toggle-state`, `when-state`, `states`, `progn`, `+`, `str`.
- Tree editing and annotations: `set-prop`, `mind-note`, `log`.
- Runtime integration tokens: `gene`, `agent`, `rootcid`.

The documented state examples include multi-step state updates and reading the resulting state. The original Studio also distinguishes mutation of a UI tree (`set-prop`) from mutation of the reactive state registry (`set-state`).

### PER adaptation rules

1. Preserve the source forms and their observable meaning where they are entity/runtime semantics.
2. Keep UI-tree construction and `set-prop` in a UI-surface adapter. PER core may store a versioned surface reference or emit a typed surface-change proposal, but it does not embed a browser renderer.
3. Keep REST, authentication, MCP, filesystem, process, and network access in explicit capability adapters. No form invokes these facilities directly.
4. Map `recordar`, `borrar`, `set-state`, and `set!` to typed proposals. A proposal is not a committed state change until the Transition Engine accepts it.
5. Keep `leer`, `get-state`, `states`, equality, arithmetic, string conversion, and pure transformations deterministic and read-only.
6. Preserve evaluation order and conditional branch behavior. An unselected branch must not produce proposals.
7. Make resource budgets, cancellation, errors, and evidence explicit. No silent coercion of errors or Zyrion Indeterminate.
8. Persisted expressions and modules require canonical encoding, language version, and compatibility checks before cross-node execution.

## Zyrion compatibility inventory

### Original AlsetOS and ATS-001

The original Zyrion domain is exactly three-valued: 0 = No/False, 1 = Yes/True, 2 = Uncertain/Indeterminate.

The original ATS-001 implementation provides:
- `Eval` for booleans, nil, and recognized strings; unknown or absent evidence yields Indeterminate.
- `And`, `Or`, and `Not` over the ternary domain.
- Human-readable values (`no`, `si`, `incierto`) in the AlsetOS layer.

The original Mind layer provides:
- `Decidir`: default policy is stop unless the result is True and the entity has `gene.ejecutar`.
- `DecidirConEstrategia`: explicit `detener` or `evaluar` handling for Indeterminate.
- `EvaluarIncierto`: consults an explicit evaluation value in entity memory; it does not grant capability by itself.

The original declarative rules engine supports `eq`, `ne`, `gt`, `gte`, `lt`, `lte`, `exists`, and `missing`. Conditions combine with AND; a rule can specify a separate result for Indeterminate. The Studio MiniNode also documents ternary list filtering. The original runtime documentation refers to fractal Zyrion evaluation from LispAI; this must become an explicit, traceable, bounded resolution coordinator in PER, not implicit recursion inside a Boolean operator.

### PER target

- Preserve the closed 0/1/2 domain and strict serialization.
- Preserve the original input-evaluation semantics, with typed evidence and explicit unknown handling.
- Preserve all original logical operators and add operators only with separately specified truth tables.
- Implement the original condition comparators and conjunction semantics over typed entity snapshots.
- Provide an explicit Indeterminate policy equivalent to Mind's stop/evaluate strategy, while keeping decision, capability authorization, and Gene execution separate.
- Implement bounded fractal escalation using the same evaluator contract at each level, recording level, evidence, context reference, budget, and terminal reason. Budget exhaustion or missing evidence remains Indeterminate.
- Expose a pure ternary filter primitive; UI list filtering is an adapter.
- Never let Zyrion or Mind grant custody, capabilities, or mutate entity state. All accepted changes still pass through `RequestTransition()`.

## Delivery sequence

| Stage | LispAI | Zyrion / Mind |
|---|---|---|
| L1–L2 / Z1–Z2 | Values, canonical reader/printer, bounded parsing | Closed ternary domain, strict encoding, K3 NOT/AND/OR |
| L3 / Z3 | Lexical environments, pure evaluator, original core forms and deterministic built-ins | Input evaluation, comparators, rule evaluation, evidence-bearing result |
| L4 | Quote, code-as-data, controlled symbolic transformations and macro expansion under budgets | Explicit bounded fractal escalation and stop/evaluate policy |
| L5 | Typed proposals for memory/state/surface/Gene/Pulse integrations | LispAI condition bridge; no authorization bypass |
| L6 | Versioned modules, AOS declarations, RootCID references, cross-node compatibility | Versioned rule semantics and reproducible resolution evidence |
| Adapters | UI tree/surface, reactive UI state, REST/auth/MCP, Studio integration | MiniNode panels, filters, Studio integration |

## Acceptance criteria

- A compatibility test exists for every original form and operator listed above.
- Pure forms are deterministic and have no hidden host effects.
- Every mutating form produces a typed proposal and is tested against accepted/rejected `RequestTransition()` outcomes.
- A failed or rejected proposal leaves the entity's committed state, RootCID lineage, custody, and outbox unchanged.
- Zyrion truth tables, rule comparators, Indeterminate handling, and fractal budgets are exhaustively tested.
- Parser/printer round-trips preserve symbolic identity; reader-reserved names cannot collide with literals.
- Persisted modules include a language/semantics version and cannot be silently interpreted under incompatible rules.
- The original repositories remain the behavioral reference; divergences require an explicit compatibility note and tests.

## Current PER implementation status (PR #23 and Core belief increment)

The first parity increment now includes:

- LispAI lexical environments with parent lookup and explicit local assignment.
- A bounded evaluator with context cancellation, step/depth budgets, and deterministic pure evaluation.
- Original core forms `recordar`, `borrar`, `leer`, `igual`, `si`, and `secuencia`. The state-changing forms return ordered typed proposals; they do not mutate committed entity memory.
- Documented pure/state forms `def`, `set!`, `progn`, `+`, and `str`.
- Zyrion's original ATS-001 input mapping, typed condition comparators, all-conditions-AND rules, separate indeterminate rule proposals, Mind's stop/evaluate policy, and an explicit bounded fractal coordinator.
- An explicit, typed PrismaTec-Core epistemic adapter: Core `0=Negated`, `1=Unknown`, `2=Affirmed` maps to PER `0=False`, `2=Indeterminate`, `1=True`; invalid values are rejected. Core Safety (`OK`, `Escalate`, `Block`) is a separate type and is never collapsed into belief.
- Typed `CoreBelief` and `CoreEvidenceRef` primitives with RootCID scope, explicit Core profile, subject–relation–object structure, evidence CID and declared provenance, canonical serialization, and explicit Zyrion adaptation.
- Local evidence-block integrity verification through `IPFSStore.VerifyCoreBeliefEvidence`; this verifies CID bytes, not source authenticity or authorization.

Still pending from the compatibility inventory: quote and symbolic transformation/macros; complete reactive state forms (`set-state`, `incf-state`, `toggle-state`, `when-state`, `states`); AOS declarations/compiler and versioned modules; Gene/agent/RootCID/Mind-note tokens; UI tree and Studio surface adapters; REST/auth adapters; Zyrion list filtering; autonomous observation scheduling; and persistent language-version compatibility. The first Gene bridge and committed-head Pulse signal are now present, but do not complete the wider Studio/Pulse compatibility surface.

The current evaluator is an incremental core, not yet full original-runtime parity. Every remaining form must receive an explicit PER semantic mapping and compatibility tests before being marked complete.


## Core belief and evidence implementation status

The current `feature/core-belief-evidence-primitives` increment adds the typed model documented in [CORE_BELIEF_MODEL.md](CORE_BELIEF_MODEL.md). Belief payloads can be canonically serialized and addressed by CID; evidence references can be checked against locally available IPFS blocks.

This is not yet a first-class persistent belief graph: belief blocks are not yet atomically linked into the entity commit DAG, and no `InferenceRecord`, ruleset registry, invalidation/recalculation, or Mind lifecycle is claimed. Those require subsequent increments through the existing entity persistence and `RequestTransition()` boundaries.


## First LISPAI → Mind → Gene → Pulse integration (PER branch)

The initial runtime bridge is implemented in `runtime/lispai_gene.go`:

- `PrepareLispGenePlan` evaluates LISPAI against one immutable entity snapshot.
- Exactly one memory proposal is allowed per plan. Multi-effect sequences are rejected rather than silently committing only a subset.
- Mind/Zyrion must produce one unambiguous True proposal matching the LISPAI target and canonical value. For `borrar`, the matched Mind rule must explicitly target the same key with an empty proposal value.
- The selected proposal becomes a `LispGeneOperation` implementing `MindProposalOperation`; it has no entity or persistence handle.
- The generated `TransitionRequest` still passes through `RequestTransition`, including authentication, authority, capability, expected version, invariants, atomic persistence, and outbox.
- Tests cover approved remember/delete, False-rule rejection, multiple-effect rejection, and an unauthorized actor being unable to commit.

`runtime.Pulse` now restores the identity-directed contract from PrismaTec-Core: target, type, data, metadata, source, timestamp, and sequence. `PulseHub` provides exact-target and broadcast subscriptions, a bounded recent log, defensive copies, payload limits, and stable-ID deduplication. The existing authenticated entity-head event is adapted to a Pulse after successful downstream outbox replication, and relayed peer events are adapted locally as well. The signal contains only RootCID, committed version, commit locator, and evidence hash; consumers still retrieve the DAG through authorized `EntitySync`. Durable remote inbox/acknowledgement, arbitrary application pulse transport, and Alset-JS UI-node addressing remain pending.

This is an integration increment, not a claim of complete LispAI, Gene, or Pulse parity.

## L4 implementation status

PER supports `(quote form)` and reader shorthand `'form`, with canonical output normalized to explicit quote. The first bounded symbolic operations are `list`, `cons`, `car`, `cdr`, `append`, `length`, `symbol?`, `atom?`, `equal?`, and recursive `subst`.

All operations are pure with respect to entity state and host capabilities. They return LispAI values, never evaluate generated code, and do not introduce `eval` or host interop. Recursive comparison/replacement is charged against the evaluator step/depth budget. This is the initial L4 substrate, not full macro or AOS compiler parity.
