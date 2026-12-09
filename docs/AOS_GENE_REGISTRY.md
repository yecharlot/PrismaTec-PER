# AOS Gene operation registry

PER's AOS Gene adapter connects an explicitly resolved contract endpoint to a
concrete, locally installed operation. A manifest cannot install executable
handlers by declaring a capability or contract.

## Registration

`AOSGeneRegistry.Register` accepts a typed registration containing:

- provider organism OID;
- exact contract name and version;
- locally chosen operation name;
- target state path;
- one supported effect (`set` or `delete`).

Registration keys are unique. Unknown effects and duplicate keys are rejected.
The current effect set is intentionally bounded; it is not a general-purpose
code execution or plugin loader.

## Preparation and execution

`PrepareAOSGenePlan`:

1. Validates the manifest and requires its RootCID to match the entity.
2. Loads the entity's current immutable AOS definition block through its
   content-addressed store. The supplied manifest must have the exact committed
   `DefinitionCID` and recomputed `AssemblyCID`; sharing only the RootCID is
   insufficient. An entity without a committed definition cannot prepare an
   AOS Gene plan.
3. Recomputes the native AOS Mind/Zyrion evaluation from the committed manifest,
   current snapshot, and supplied Core beliefs. The caller-supplied evaluation
   must match the recomputed result; a fabricated or altered `MindEvaluation`
   cannot authorize Gene. `PrepareAOSGenePlanWithMindOptions` supports bounded
   fractal resolution; its resolver must be deterministic and side-effect-free
   because the evaluation is independently repeated at the execution boundary.
4. Uses only bindings present in the selected `AOSAssemblyPlan`; a declared
   organism excluded from assembly cannot be activated by Gene.
5. Finds exactly one registered operation attached to an assembly binding for
   the selected consumer.
6. Requires Mind to report `MindProposedActions` with both epistemic and
   final Zyrion values equal to True.
7. Requires exactly one matching action for the registered target path and
   current entity version.
8. Records the accepted decision as a `CognitiveRecord` and returns a plan.

A Zyrion value of 2 that remains unresolved never produces a plan. The
`AOSGeneOperation` receives only a draft `MutableState`; it cannot access
the entity, store, network, or authority. The plan must be converted into a
`TransitionRequest` and committed through `Entity.RequestTransition`.

## Authority boundary

Actor ID and capability are supplied explicitly when creating the transition
request. Neither AOS `capabilities` declarations, `provides` / `requires`
contracts, nor registry entries grant authority. PER still authenticates the
actor and checks authority, expected version, cognition linkage, invariants,
atomic record/outbox persistence, and only then changes local entity state.

The current adapter supports typed state `set` and `delete` operations. It does
not yet invoke arbitrary provider methods, external services, UI events, or
deployment targets. Those require separate, explicitly authorized adapters.
