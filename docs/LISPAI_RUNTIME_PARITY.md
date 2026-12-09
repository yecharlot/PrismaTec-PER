# LISPAI runtime parity and transition boundary

## Reference scope

This comparison is against the source currently present in `yecharlot/AlsetOS` (main), not an assumed or aspirational language specification. The original `lispai/lispai.go` is a minimal interpreter for `(recordar clave valor)`; `lispai/aos_parse.go` supplies the original S-expression tokenizer/parser used by AOS declarations. Original `mind/mind.go`, `zyrion/zyrion.go`, `gene/gene.go`, and `pulso/pulso.go` define the initial gate, ternary value, capability registry, and pulse signal respectively.

## Parity and PER adaptation

| Original AlsetOS concept | PER implementation | Status / boundary |
| --- | --- | --- |
| S-expression forms and comments | `ParseLispValue`, bounded reader | Preserved and hardened: UTF-8, depth, token, input limits, quoted data |
| `recordar` | `LispProposalRemember` + `LispMemoryOperation` | Preserved as a staged memory write; only committed by `RequestTransition` |
| `borrar` | `LispProposalDelete` + `LispMemoryOperation` | Staged deletion; authority, version, invariants, evidence and atomic persistence apply |
| `leer` | read-only snapshot-backed evaluator form | Reads committed snapshot; never reads an entity's mutable map |
| `igual`, `si`, `secuencia` | native evaluator forms | Preserved; `si` treats Zyrion 2 as indeterminate and evaluates neither branch |
| Symbolic forms | `quote`, `list`, `cons`, `car`, `cdr`, `append`, `length`, `subst`, predicates, structural equality | Extended symbolic/metaprogramming surface with bounded traversal and output |
| Mind gate | `EvaluateMind`, `EvaluateAOSManifestMind` | Native Mind/Zyrion coordination; proposals are not authority |
| Zyrion ternary | `ZyrionFalse=0`, `ZyrionTrue=1`, `ZyrionIndeterminate=2` | 2 remains explicit; bounded fractal resolution retains scope and trace |
| Gene | typed PER operations and `AOSGeneRegistry` | Explicitly installed bounded operation; declaration is not registration or permission |
| Pulse | committed entity-head events and `PulseHub` | Emitted after committed transition/replication boundary; advisory, never source of truth |

## LISPAI memory commit path

1. Parse one form with `ParseLispValue`.
2. Evaluate against a read-only `Snapshot.Data()` memory view using `EvaluateLisp`.
3. Evaluation returns ordered `LispProposal` values; it does not mutate the entity.
4. `NewLispMemoryOperation` validates proposal kinds, keys, canonical values, and aggregate size, then defensively copies them.
5. The caller constructs a `TransitionRequest` with an explicit actor and capability.
6. `Entity.RequestTransition` authenticates, checks authority and expected version, applies the operation to an isolated draft, checks invariants, creates causal evidence, and atomically persists the record plus outbox before changing local committed state.

The adapter does not infer an actor, capability, RootCID, or permission from LISPAI source. A source declaration cannot register a Gene or authorize itself. Failed authentication, authority, version, invariant, or persistence checks leave committed memory unchanged.

## Intentional non-parity

PER does not reproduce the original direct writes to `organismo.Memoria`, `fmt.Printf` pulse side effects, or arbitrary mutation through a `Gene` pointer. Those behaviors are incompatible with persistent identity, custody, recovery, and a single auditable transition boundary. Their intended semantics are represented through staged proposals, typed operations, and post-commit advisory pulses.

The current PER evaluator is a bounded symbolic runtime, not a complete Common Lisp implementation. It does not claim support for arbitrary macros, closures, recursion, dynamic loading, filesystem/network primitives, or host reflection. Such features require explicit language and capability design rather than implicit access.

## Compatibility note

The immutable AOS definition block currently uses schema version 2 because it persists the canonical assembly CID. Schema-v1 migration is not implemented; deployments with persisted schema-v1 AOS definition blocks must migrate explicitly before relying on schema-v2 recovery.
