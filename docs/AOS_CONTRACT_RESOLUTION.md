# AOS contract resolution in PER

`ResolveAOSContracts` validates the typed AOS manifest and returns the explicit
consumer-to-provider edges declared by `bind`.

## Resolution rules

- Every `requires` declaration must be satisfied by exactly one explicit binding.
- A binding must reference an existing consumer and provider in the same manifest.
- The consumer must declare the exact contract name and version as `requires`.
- The provider must declare the same exact contract name and version as `provides`.
- Missing, duplicate, dangling, or incompatible bindings fail closed.
- The resolver does not infer a provider, coerce versions, or resolve across RootCID/manifest boundaries.
- An organism with no requirements resolves to an empty binding set.

Version matching is intentionally exact at this stage. No semantic-version range language
has been defined in the source AOS contract, so PER does not invent one.

## Authority boundary

A resolved binding is interface metadata, not an authorization credential. It does not
grant a capability, authenticate an actor, authorize a transition, or invoke a Gene.
Executable work remains subject to the existing Mind/Zyrion decision and
`Entity.RequestTransition` checks for authentication, authority, capability,
expected version, invariants, and atomic persistence.

The current LISPAI Gene adapter remains a constrained memory-operation bridge: it prepares
one symbolic proposal, requires a matching Mind-approved action, and submits it through
the ordinary transition boundary. It does not yet dispatch arbitrary AOS provider methods.
That requires a separate typed operation registry and explicit mapping from a resolved
contract endpoint to a PER operation; it is deliberately not inferred from descriptive
AOS capabilities.
