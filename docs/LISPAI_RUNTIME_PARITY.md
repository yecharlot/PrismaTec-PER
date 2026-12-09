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
| `(recordar key value)` | Evaluates value and immediately writes organism memory | Produces a typed `LispProposalRemember`; `PrepareLispGenePlan` binds exactly one proposal to Mind/Zyrion and Gene |
| `(borrar key)` | Immediately deletes a memory key | Produces `LispProposalDelete`; requires a matching Mind action and normal transition authorization |
| `(leer key)` | Reads organism memory; absent key yields empty string | Reads a caller-supplied immutable snapshot; absent key yields LispAI nil |
| `(igual a b)` | Compares evaluated textual values; returns `si` or `no` | Pure typed comparison; returns `si` or `no` |
| `(si condition action)` | Executes action only when condition is `si` | Supports the original two-branch form plus an optional else; Zyrion 2/ `incierto` executes neither branch |
| `(secuencia ...)` | Evaluates forms in order and accumulates immediate change count | Evaluates in order and accumulates ordered proposals; a Gene plan currently accepts exactly one effect per transition |

The bounded PER reader additionally supports comments, quoted strings with escapes, signed integers, symbols, nil, and quote shorthand. The evaluator adds lexical environments, `def`, `set!`, `progn`, `+`, `str`, `quote`, list construction/transforms, predicates, structural equality, and `subst`. These are PER extensions, not claims about the original six-form evaluator.

## The only effectful LISPAI route

The supported effect pipeline is:

1. Parse source with `ParseLispValue`.
2. Evaluate against one immutable `Entity.Snapshot()` using `EvaluateLisp`.
3. Obtain ordered typed proposals. Evaluation itself never mutates committed memory.
4. `PrepareLispGenePlan` currently requires exactly one proposal per plan. It evaluates Mind/Zyrion, requires one unambiguous True action matching RootCID, observed version, target key, and canonical value, and creates the cognitive record.
5. The plan produces a `TransitionRequest` with an explicit actor and capability.
6. `Entity.RequestTransition` authenticates the actor, checks authority/capability and expected version, applies Gene to an isolated draft, checks invariants, creates causal evidence, and atomically persists the record plus outbox before changing local committed state.

There is deliberately no second adapter that commits raw LISPAI proposals without Mind/Zyrion. A proposal is not an authorization credential. LISPAI source cannot select its own actor, capability, RootCID, custody, or permission. A failed or rejected transition leaves committed state unchanged.

## Mind, Zyrion, Gene and Pulse boundaries

- Mind coordinates evidence-backed evaluation and proposes or abstains; it does not authorize.
- PER's AlsetOS Zyrion profile is `0=False`, `1=True`, `2=Indeterminate`. State 2 remains explicit; bounded fractal resolution carries scope and trace, and unresolved 2 cannot produce an executable Gene action.
- Gene executes only the exact accepted proposal inside the transition draft. It receives no Entity, persistence, network, or authority handle.
- Pulse is derived from committed entity-head events and remains advisory. The entity DAG and authorized synchronization remain the source of truth.

## Intentional semantic differences and remaining scope

PER changes immediate memory writes into staged proposals and versioned commits. It also distinguishes a missing memory value as LispAI nil instead of the original evaluator's empty string. The original `secuencia` could commit multiple immediate writes in one interpreter call; the current Gene bridge rejects multi-effect programs rather than silently committing a partial sequence. Multi-effect atomic Gene plans remain an explicit future integration item.

The current evaluator is a bounded symbolic runtime, not a complete Common Lisp implementation. It does not claim arbitrary macros, closures, unrestricted recursion, dynamic loading, filesystem/network primitives, UI rendering, REST execution, or host reflection. The Alset-LISPAI-Runtime / Studio surface forms require separate typed adapters; they must not be interpreted as implicit host powers.

## AOS definition compatibility

The immutable AOS definition block currently uses schema version 2 because it persists the canonical assembly CID. Schema-v1 migration is not implemented. Deployments with persisted schema-v1 AOS definition blocks must migrate explicitly before relying on schema-v2 recovery.
