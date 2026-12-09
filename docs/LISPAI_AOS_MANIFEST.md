# LISPAI-AOS manifests in PER

## Purpose

PER now defines a typed, versioned representation for the declarative model used by AlsetOS. It preserves the important AOS concepts without importing AlsetOS's UI runtime, filesystem deployment behavior, or authority assumptions into the persistent-entity kernel.

The current increment includes a bounded pure source compiler from the original AlsetOS S-expression surface into the typed manifest, plus the manifest validator. It is not yet a rule interpreter, UI renderer, assembler, or deployment engine. Those adapters remain separate.

## Identity and versioning

An AOSManifest contains:

- RootCID: the stable conceptual identity of the persistent organism.
- SchemaVersion: the version of this PER manifest schema.
- Version: the application/flow definition version.
- DefinitionCID(): the CIDv1/raw/SHA-256 content address of the canonical manifest bytes.

A manifest update creates a new DefinitionCID; it does not mint or replace RootCID. This keeps definition evolution separate from organism identity, custody (NodeID), and transport (PeerID).

Canonicalization sorts set-like organism declarations, capabilities, goals, contracts, and binds. It preserves order where order is meaningful, including rules, assembly steps, tests, and UI children. Input structures are defensively copied before canonicalization.

## Preserved AOS concepts

| AlsetOS declaration | PER representation |
| --- | --- |
| flow, version, desc | Manifest header |
| orge, kind, cap, goal | AOSOrganismDecl |
| provides, requires, bind | Versioned contracts and explicit bindings |
| state | JSON-typed initial state |
| rule, when, then, indeterminate | Typed rule and condition records |
| surface, ui | Declarative AOSUINode trees |
| assemble, test, deploy | Explicit manifest sections |

UI declarations remain presentation descriptions. They do not become kernel capabilities. Likewise, capabilities in an organism declaration describe intended functionality; they do not add entries to PER's Authority, authenticate an actor, or authorize a transition.

## Trust boundary

The manifest validator checks structure and references only. It does not execute rules, apply initial state, resolve contracts dynamically, render UI, or deploy artifacts. Any future runtime adapter must preserve these boundaries:

1. Mind and Zyrion evaluate observations and rules; Zyrion values remain 0=False, 1=True, 2=Indeterminate.
2. Indeterminate remains an explicit state and may enter the bounded self-similar/fractal resolution path. It must not be silently coerced to False or True.
3. Gene may prepare an operation, but a declaration is not an authorization credential.
4. All committed mutations still pass through Entity.RequestTransition(), including actor authentication, authority/capability checks, expected version, invariants, causal evidence, and atomic persistence/outbox.
5. Pulse is advisory communication after committed changes; the immutable entity DAG remains the source of truth.

## Source compiler coverage\n\n`CompileLISPAIAOS(source, rootCID)` accepts multiple top-level forms and the original `flow` / `orge` declarations. The current compiler maps flow version and description, nested or top-level organisms, kinds, descriptive capabilities, goals, versioned `provides` / `requires` contracts, explicit binds, initial state, `rule` / `when` / `then` / `indeterminate`, UI trees, assembly, tests, deployment descriptors, and the legacy `gene` / `mind` / `pulse` flow annotations. It returns a validated manifest and performs no I/O or evaluation.\n\nUnsupported or unknown declarations fail closed with an error rather than being silently ignored. The reader enforces its existing input, token, and nesting budgets. UI declarations are data only; their `emit` and `bind` labels do not trigger events or access state. Legacy gene/mind/pulse annotations are retained as metadata until their dedicated PER adapters are integrated.\n\n## Validation covered by this increment

- Required schema and RootCID fields.
- Unique organism OIDs and valid assembly references.
- Versioned consumer/provider contract compatibility.
- Supported condition operators and valid JSON values (including explicit null).
- Active UI surface references and bounded recursive UI trees.
- Valid test operations and deployment target declarations.
- Deterministic canonical bytes and content CID stability across equivalent declaration ordering.
- A new manifest version changes its DefinitionCID while preserving RootCID.\n- Declarative rules adapt to native Zyrion comparators without changing the organism RootCID.\n- Rule-level Indeterminate activates bounded fractal resolution; unresolved 2 remains a sink and is persisted with its trace.

## Next integration work

`AOSManifest.MindRules()` converts typed rules to native Zyrion conditions, and `EvaluateAOSManifestMind()` checks Core RootCID alignment before evaluating them against an immutable snapshot. Indeterminate rule results enter the same bounded fractal resolver used by Mind's belief gate. Each rule retains its own resolution trace in the cognitive record. A terminal 2 remains unresolved and cannot produce an executable action; only a resolved True result may propose the rule's True branch.\n\nUI rendering, contract resolution, assembly, and deployment remain separate adapters. No parser or adapter should gain host filesystem, network, or direct entity mutation access merely because the source declares a capability.


## Immutable definition lineage in PER

A committed definition is represented by `AOSDefinitionBlock`:

- `RootCID` binds it to the stable organism identity.
- `DefinitionCID` addresses the canonical manifest bytes.
- `PreviousBlockCID` links to the preceding version-bound definition block.
- `EffectiveEntityVersion` binds the definition to the transition that introduced it.
- The block's own CID addresses this complete lineage envelope.

A definition change is accepted only through `Entity.RequestTransition()` with the dedicated `aos:define` capability and a manifest whose RootCID matches the entity. The normal authentication, authority, expected-version, operation, invariant, and atomic persistence gates still apply. A declared AOS capability never grants this PER capability.

The definition block, record, outbox envelope, entity commit, and head pointer are staged in the same Pebble batch. Later transitions carry the current definition block CID forward without rewriting the block. Recovery verifies the commit-to-record reference and walks the predecessor chain. Peer synchronization fetches and verifies each referenced definition block before installing the entity DAG atomically.

The definition block is metadata, not an authorization credential. This phase binds it to an already-authorized transition; it does not yet provide a standalone cryptographic signature over every AOS source declaration.
