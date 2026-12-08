# LISPAI-AOS manifests in PER

## Purpose

PER now defines a typed, versioned representation for the declarative model used by AlsetOS. It preserves the important AOS concepts without importing AlsetOS's UI runtime, filesystem deployment behavior, or authority assumptions into the persistent-entity kernel.

The current increment is the **manifest data model and validator**. It is not yet a complete .aos source compiler, rule interpreter, UI renderer, assembler, or deployment engine. Those adapters must be implemented and tested separately.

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

## Validation covered by this increment

- Required schema and RootCID fields.
- Unique organism OIDs and valid assembly references.
- Versioned consumer/provider contract compatibility.
- Supported condition operators and valid JSON values (including explicit null).
- Active UI surface references and bounded recursive UI trees.
- Valid test operations and deployment target declarations.
- Deterministic canonical bytes and content CID stability across equivalent declaration ordering.
- A new manifest version changes its DefinitionCID while preserving RootCID.

## Next integration work

The next stages are the bounded LISPAI-AOS reader/compiler, conversion from the original AlsetOS syntax into this typed model, and a pure adapter that evaluates supported declarative rules through Mind/Zyrion. UI rendering, contract resolution, assembly, and deployment remain separate adapters. No parser or adapter should gain host filesystem, network, or direct entity mutation access merely because the source declares a capability.
