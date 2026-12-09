# AOS assembly planning in PER

`AssembleAOSManifest` compiles a validated AOS manifest into a deterministic
composition plan. It is a planning operation, not a runtime deployment or
execution facility.

## Membership and ordering

- When `assemble` is declared, its OIDs define the selected composition.
- When `assemble` is empty, all organisms declared in the manifest are included.
- Every selected consumer/provider binding must have both endpoints selected.
- Contract requirements are resolved only through `ResolveAOSContracts` and
  explicit, exact-version `bind` declarations.
- Providers precede their consumers in the generated order.
- Independent ready organisms are ordered lexicographically by OID, making
  output stable regardless of declaration/map iteration order.
- Duplicate members, partial binding boundaries, unresolved contracts, and
  dependency cycles fail closed.

## Identity and content addressing

The plan preserves each organism OID and the manifest RootCID. It contains
references to declared organism metadata; it does not merge identities or
create new organism identities. `DefinitionCID` identifies the canonical
manifest, while `AssemblyCID` addresses the canonical composition payload
(including selected organisms, resolved edges, and execution order).

## Authority and execution boundary

An assembly plan is descriptive metadata. It does not grant capabilities,
authenticate actors, create Gene registrations, invoke operations, mutate
entity state, perform network I/O, or deploy UI/device artifacts. Existing
Mind/Zyrion evaluation, explicit Gene operation registration, and
`Entity.RequestTransition` remain separate gates. Zyrion value 2 remains
indeterminate and cannot be converted into an executable assembly action.


## Persistent assembly linkage

Each version-bound `AOSDefinitionBlock` also stores the `AssemblyCID` produced
from its manifest. The block schema is version 2. Validation recomputes the
composition plan and rejects a missing or substituted assembly CID. Since the
existing definition block is already a dependency of the entity commit DAG,
recovery and peer synchronization verify the same assembly plan without
introducing a second mutable head or a separate execution channel. The plan
remains metadata only; commit authorization still belongs to
`Entity.RequestTransition`.
