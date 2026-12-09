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
3. Re-runs explicit contract resolution; it does not trust a caller-supplied
   binding list.
4. Finds exactly one registered operation attached to a binding for the
   selected consumer.
5. Requires Mind to report `MindProposedActions` with both epistemic and
   final Zyrion values equal to True.
6. Requires exactly one matching action for the registered target path and
   current entity version.
7. Records the accepted decision as a `CognitiveRecord` and returns a plan.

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
