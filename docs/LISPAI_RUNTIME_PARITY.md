# LISPAI runtime parity and transition boundary

## Reference inspected

The compatibility baseline is the current `main` source of `yecharlot/AlsetOS`, specifically:

- `lispai/evaluador.go`: recursive evaluator and the six original core forms.
- `lispai/lispai.go`: initial interpreter entry point.
- `lispai/aos_parse.go`: S-expression tokenizer/parser used by AOS.
- `mind/mind.go`, `zyrion/zyrion.go`, `gene/gene.go`, `pulso/pulso.go`: original Mind gate, ternary value, Gene registry and Pulse signal.

The original evaluator returns a textual value and a count of direct memory changes. Its mutation semantics are immediate against `organismo.Memoria`; PER intentionally does not reproduce that unsafe commit behavior.

## Core form parity

| Original AlsetOS form | Original behavior | PER behavior |
| --- | --- | --- |
| `(recordar key value)` | Evaluates value and immediately writes organism memory | Produces a typed `LispProposalRemember`; `PrepareLispGenePlan` binds every proposal in a sequence to a distinct Mind/Zyrion action and one Gene batch |
| `(borrar key)` | Immediately deletes a memory key | Produces `LispProposalDelete`; requires a matching Mind action and normal transition authorization |
| `(leer key)` | Reads organism memory; absent key yields empty string | Reads a caller-supplied immutable snapshot; absent key yields LispAI nil |
| `(igual a b)` | Compares evaluated textual values; returns `si` or `no` | Pure typed comparison; returns `si` or `no` |
| `(si condition action)` | Executes action only when condition is `si` | Supports the original two-branch form plus an optional else; Zyrion 2/ `incierto` executes neither branch |
| `(secuencia ...)` | Evaluates forms in order and accumulates immediate change count | Evaluates in order and accumulates ordered proposals; Gene prevalidates the full batch and applies it in one atomic transition |

The bounded PER reader additionally supports comments, quoted strings with escapes, signed integers, symbols, nil, and quote shorthand. The AlsetState-compatible forms now include `get-state`/`set-state`, `incf-state`, `toggle-state`, `when-state`, and `states`. State reads observe the immutable snapshot plus the current evaluation's ordered staged-write overlay, so `(progn (set-state ...) (get-state ...))` has read-your-writes semantics without mutating committed entity memory. `states` returns a deterministic key-sorted list. The evaluator adds lexical environments, `def`, `set!`, `progn`, `+`, `str`, `quote`, list construction/transforms, predicates, structural equality, and `subst`. These are PER extensions, not claims about the original six-form evaluator.

## The only effectful LISPAI route

The supported effect pipeline is:

1. Parse source with `ParseLispValue`.
2. Evaluate against one immutable `Entity.Snapshot()` using `EvaluateLisp`.
3. Obtain ordered typed proposals. Evaluation itself never mutates committed memory.
4. `PrepareLispGenePlan` requires one distinct, unambiguous True Mind/Zyrion action for every proposal. Every action must match the same RootCID and observed version plus the proposal's target and canonical value. The cognitive record stores the complete accepted action set.
5. The plan produces a `TransitionRequest` with an explicit actor and capability.
6. `Entity.RequestTransition` authenticates the actor, checks authority/capability and expected version, verifies the complete Mind approval set, applies the prevalidated Gene batch to one isolated draft, checks invariants once over the resulting state, creates causal evidence, and atomically persists one record plus outbox before changing local committed state. A multi-effect sequence advances the entity version exactly once.

There is deliberately no second adapter that commits raw LISPAI proposals without Mind/Zyrion. A proposal is not an authorization credential. LISPAI source cannot select its own actor, capability, RootCID, custody, or permission. A failed or rejected transition leaves committed state unchanged.

## Mind, Zyrion, Gene and Pulse boundaries

- Mind coordinates evidence-backed evaluation and proposes or abstains; it does not authorize.
- PER's AlsetOS Zyrion profile is `0=False`, `1=True`, `2=Indeterminate`. State 2 remains explicit; bounded fractal resolution carries scope and trace, and unresolved 2 cannot produce an executable Gene action.
- Gene executes only the exact accepted proposal inside the transition draft. It receives no Entity, persistence, network, or authority handle.
- Pulse is derived from committed entity-head events and remains advisory. The entity DAG and authorized synchronization remain the source of truth.

## Intentional semantic differences and remaining scope

PER changes immediate memory writes into staged proposals and versioned commits. It also distinguishes a missing memory value as LispAI nil instead of the original evaluator's empty string. The original `secuencia` could commit multiple immediate writes in one interpreter call. PER preserves ordered multi-effect semantics but changes the commit contract: every effect needs a distinct True Mind/Zyrion action, the complete batch is prevalidated, and all effects share one version increment and one atomic record/outbox commit. If any action is missing, ambiguous, stale, unauthorized, or violates an invariant, none of the effects become committed.

The current evaluator is a bounded symbolic runtime, not a complete Common Lisp implementation. It does not claim arbitrary macros, closures, unrestricted recursion, dynamic loading, filesystem/network primitives, UI rendering, REST execution, or host reflection. The Alset-LISPAI-Runtime / Studio surface forms require separate typed adapters; they must not be interpreted as implicit host powers.

## AOS definition compatibility

New immutable AOS definition blocks are written as schema version 2 and persist the canonical assembly CID. Readers retain schema-v1 compatibility: a v1 block is decoded using its original canonical field shape, its assembly is recomputed in memory, and its original content CID remains unchanged. A v2 definition may continue a v1 predecessor chain. No bulk rewrite or historical CID migration is performed; old v1 blocks remain immutable.
