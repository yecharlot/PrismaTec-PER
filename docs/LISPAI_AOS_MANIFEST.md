# LISPAI-AOS manifests in PER

## Purpose and current scope

PER compiles the declarative LISPAI-AOS model from AlsetOS into a typed, versioned manifest. It preserves organism declarations, contracts, rules, initial state, UI descriptions, assembly membership, tests, and deployment descriptors without importing AlsetOS's browser UI runtime or host-side deployment privileges into the persistent-entity kernel.

This is not merely a parser. The implemented path includes:

1. Bounded source compilation and manifest validation.
2. Explicit versioned contract resolution.
3. Deterministic assembly planning.
4. Native Mind/Zyrion rule evaluation.
5. Typed Gene operation preparation.
6. Immutable definition lineage committed in the entity DAG and verified during recovery/synchronization.

It is not a UI renderer, REST client, browser runtime, or deployment engine. Those are adapters outside the PER kernel boundary.

## Identity and versioning

An `AOSManifest` contains:

- `RootCID`: stable identity of the persistent organism.
- `SchemaVersion`: version of the PER manifest schema.
- `Version`: application/flow definition version.
- `DefinitionCID()`: content address of canonical manifest bytes.

A manifest update creates a new `DefinitionCID`; it does not mint or replace `RootCID`. This keeps definition evolution separate from organism identity, custody (`NodeID`), and transport (`PeerID`).

Canonicalization sorts set-like declarations and preserves order-sensitive rules, assembly steps, tests, and UI children.

## Compiler coverage

`CompileLISPAIAOS(source, rootCID)` accepts multiple top-level forms and the original `flow` / `orge` declarations. It maps:

| AlsetOS declaration | PER representation |
| --- | --- |
| `flow`, `version`, `desc` | Manifest header |
| `orge`, `kind`, `cap`, `goal` | `AOSOrganismDecl` |
| `provides`, `requires`, `bind` | Versioned contracts and explicit bindings |
| `state` | JSON-typed initial state |
| `rule`, `when`, `then`, `indeterminate` | Typed rules and conditions |
| `surface`, `ui` | Declarative `AOSUINode` trees |
| `assemble`, `test`, `deploy` | Explicit manifest sections |
| Legacy `gene`, `mind`, `pulse` annotations | Preserved metadata, not executable authority |

Unknown declarations fail closed. Compilation performs no I/O, evaluation, entity mutation, UI rendering, or deployment. The compiler recognizes the supported Alset Studio surface and connector vocabulary (including layout, input, card, metric, list/table/nav, REST/Pulse consumers, login/auth-gate, theme, view-agent, and MCP descriptors) and preserves attributes such as `on-click` and `action` as canonical symbolic data. UI `emit`, `bind`, and action labels do not trigger events or access entity state.

## Contract resolution and assembly

`ResolveAOSContracts(manifest)` requires every `requires` declaration to be satisfied by exactly one explicit `bind` to a provider in the same manifest. Contract name and version must match exactly. Missing, duplicate, dangling, self-referential, or incompatible bindings fail closed. There is no implicit provider discovery, version coercion, or authority grant.

`AssembleAOSManifest(manifest)` produces a deterministic plan:

- An explicit `assemble` list selects members; an empty list selects all declared organisms.
- Every selected binding must include both consumer and provider.
- Provider dependencies are ordered before consumers, with deterministic tie-breaking.
- Duplicate/unknown members, partial bindings, and dependency cycles are rejected.
- The plan carries `RootCID`, `DefinitionCID`, and `AssemblyCID`.

Assembly planning does not merge identities, mutate an entity, register Gene handlers, grant authority, execute operations, or deploy artifacts.

## Mind, Zyrion, and Gene

`AOSManifest.MindRules()` converts typed rules into native PER Mind/Zyrion rules. `EvaluateAOSManifestMind()` checks Core belief RootCID alignment and evaluates against an immutable entity snapshot. Rule-level Indeterminate enters the bounded fractal resolver; unresolved 2 remains a sink and cannot produce an executable action.

`AOSGeneRegistry` is an explicit, concurrency-safe registry keyed by provider OID, contract, version, and operation. The manifest cannot register executable handlers. `PrepareAOSGenePlan`:

- Requires the exact immutable definition already committed to the entity, including matching DefinitionCID and AssemblyCID.
- Recomputes Mind/Zyrion evaluation from the committed manifest, current snapshot, and Core beliefs; caller-supplied evaluation tampering is rejected.
- Uses only bindings and organisms in the selected assembly.
- Requires a True epistemic gate, a True Zyrion action, and exactly one matching operation registration.
- Produces a plan, not a commit.

The currently supported Gene effects are bounded state `set` and `delete`. Arbitrary provider methods, external REST calls, filesystem access, UI events, and deployment are not implemented by this registry. The plan retains explicit actor and capability inputs; AOS declarations never grant PER authority.

All committed changes still pass through `Entity.RequestTransition()`: authentication, authority/capability, expected version, isolated draft, invariants, causal evidence, and atomic persistence of record plus outbox.

## Immutable definition and assembly lineage

A committed definition is represented by `AOSDefinitionBlock`:

- `RootCID` binds it to the persistent organism identity.
- `DefinitionCID` addresses canonical manifest bytes.
- `AssemblyCID` addresses the deterministic assembly plan.
- `PreviousBlockCID` links to the preceding version-bound definition block.
- `EffectiveEntityVersion` binds the definition to the transition that introduced it.

The block, record, outbox envelope, entity commit, and head pointer are staged in the same Pebble batch. Later transitions carry the current definition CID forward. Recovery verifies the commit-to-record reference and predecessor chain. Peer synchronization fetches and verifies definition dependencies before atomically installing the entity DAG.

The definition block is metadata, not an authorization credential. A definition change is accepted only through an authorized `RequestTransition()` using the dedicated `aos:define` capability and a manifest whose RootCID matches the entity. The block is bound to an authorized transition, but a standalone cryptographic signature over every source declaration is not yet provided.

The definition block schema is currently version 2 because it includes `AssemblyCID`. Automatic migration from schema version 1 is not implemented; deployments with persisted v1 blocks require an explicit migration before relying on v2 recovery.

## UI, REST, Pulse, and deployment boundary

PER stores and validates UI trees, Studio component/connector descriptors, deployment descriptors, tests, and legacy annotations as declarative data. It does not currently render those UI nodes, run browser state bindings, execute REST/API connectors, provide auth-gate/session UI behavior, launch Studio components, or deploy PWAs. Those features belong in explicit adapters that submit any entity mutation through PER authority and transition controls.

Pulse in PER is generated from committed entity-head events and remains advisory. It does not replace the content-addressed DAG, outbox, or authorized peer synchronization.

## Validation covered

- Required schema and RootCID fields; unique organism OIDs and valid references.
- Explicit version-matched contracts and deterministic assembly.
- Supported Zyrion operators and typed JSON values, including explicit null.
- Bounded recursive UI declarations and active surface references.
- Valid test/deployment descriptors.
- Stable canonical manifest bytes and DefinitionCID.
- AssemblyCID recomputation and immutable predecessor lineage.
- Mind/Zyrion evaluation and explicit Gene registration/authority boundaries.
- Recovery and peer synchronization of definition dependencies.

The AOS manifest schema and its assembly-linked definition block have separate versioning. The current schema-v2 definition block has no automatic v1 migration.
