# LispAI and Zyrion — Original Capability Parity

## Purpose

This document is the compatibility inventory for bringing the LispAI and Zyrion capabilities found in the original AlsetOS and Alset-LISPAI-Runtime repositories into PrismaTec PER.

The objective is semantic and behavioral continuity, not a source-code transplant. PER remains the authority-bearing persistent-entity runtime. Original Studio, browser, UI, REST, and deployment facilities are adapters or consumers; they must not become implicit host powers inside the PER interpreter.

## Source repositories inspected

- `yecharlot/AlsetOS`: `lispai/lispai.go`, `lispai/evaluador.go`, `lispai/aos_parse.go`, `zyrion/zyrion.go`, `internal/ats001/zyrion/zyrion.go`, `mind/mind.go`, `declarativo/aos.go`, `declarativo/manifest.go`, and their tests/documentation.
- `yecharlot/Alset-LISPAI-Runtime`: `README.md`, `MANUAL.es.md`, `docs/LISPAI_FORMS.md`, `docs/ALSETSTATE_LISPAI.es.md`, `docs/MININODE.md`, and `docs/AGENTS_REST_PULSE.md`.

The second repository is primarily Alset Studio and its app/UI runtime. Its documented LispAI forms are part of the compatibility target, but their UI and browser effects belong behind explicit PER adapters.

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

## Current PER implementation status (PR #22)

The first parity increment now includes:

- LispAI lexical environments with parent lookup and explicit local assignment.
- A bounded evaluator with context cancellation, step/depth budgets, and deterministic pure evaluation.
- Original core forms `recordar`, `borrar`, `leer`, `igual`, `si`, and `secuencia`. The state-changing forms return ordered typed proposals; they do not mutate committed entity memory.
- Documented pure/state forms `def`, `set!`, `progn`, `+`, and `str`.
- Zyrion's original ATS-001 input mapping, typed condition comparators, all-conditions-AND rules, separate indeterminate rule proposals, Mind's stop/evaluate policy, and an explicit bounded fractal coordinator.

Still pending from the compatibility inventory: quote and symbolic transformation/macros; complete reactive state forms (`set-state`, `incf-state`, `toggle-state`, `when-state`, `states`); AOS declarations/compiler and versioned modules; Gene/agent/RootCID/Mind-note/Pulse tokens; UI tree and Studio surface adapters; REST/auth adapters; Zyrion list filtering and deeper Mind integration; persistent language-version compatibility.

The current evaluator is an incremental core, not yet full original-runtime parity. Every remaining form must receive an explicit PER semantic mapping and compatibility tests before being marked complete.
