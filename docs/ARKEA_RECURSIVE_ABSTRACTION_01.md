# ARKEA — Bounded Recursive Abstraction Planning 0.1

## Purpose

This increment turns recursive abstraction from a descriptive idea into a bounded planning contract. It does not claim that ARKEA can yet discover arbitrary abstractions from unrestricted natural language.

The implemented path is:

1. An observed PER snapshot supplies the identity and version boundary.
2. A structured intellectual need describes a capability gap and cites evidence.
3. The three permanent assessments (internal, relational, external) identify structural insufficiency.
4. Existing source abstractions and their declared capabilities provide provenance.
5. A candidate capability is proposed and independently assessed.
6. A caller-supplied decomposition policy may express the larger need as subordinate needs.
7. ARKEA evaluates the resulting tree deterministically under explicit depth and node budgets.
8. Every candidate remains provisional. A candidate fingerprint is not a RootCID and grants no authority.

## Recursive abstraction contract

Let an abstraction at level n be represented as:

A_n = (I_n, R_n, C_n, K_n, P_n, E_n)

where:

- I_n: identity and version scope;
- R_n: declared relations;
- C_n: declared capabilities;
- K_n: constraints;
- P_n: provenance;
- E_n: evidence references.

A structural insufficiency is not inferred from absence alone. It must be supplied as an evidence-bearing assessment and classified as FailureStructuralInsufficiency. Only then may the existing candidate generator propose a new abstraction.

A recursive decomposition is a finite rooted tree T = (N, parent, depth). Each node v in N carries its own CandidateRequest. The planner enforces:

- all nodes bind to the same (RootCID, EntityVersion) snapshot;
- every need ID is unique;
- every node independently passes the structural-insufficiency gate;
- every candidate is independently assessed across all three dimensions;
- child lineage records the parent need and parent candidate fingerprint;
- depth is at most 16 and total evaluated nodes at most 256;
- budget exhaustion is reported as Truncated with a deferred-node count;
- cancellation is observed between nodes;
- Zyrion Indeterminate is retained and never promoted to eligibility.

The tree edge records decomposition lineage, not ownership, authority, truth, or an executable dependency. A provisional candidate does not become a source abstraction for its children. That requires a later explicit promotion/commit protocol and a new PER version boundary.

## Implemented in this increment

- RecursiveAbstractionNode, RecursiveAbstractionOptions, RecursiveAbstractionEntry, and RecursiveAbstractionPlan.
- PlanRecursiveAbstractions, a pure deterministic evaluator over a supplied decomposition tree.
- Snapshot binding, duplicate-ID rejection, stable child ordering, parent-candidate lineage, cancellation, and explicit resource limits.
- Tests for deterministic order, lineage, indeterminate preservation, duplicate IDs, mixed snapshots, cancellation, and bounded deferral.

## Still pending

This is not the final recursive-abstraction engine. The following are deliberately not claimed:

1. Autonomous decomposition: no general semantic operator yet converts an arbitrary natural-language need into a justified decomposition tree.
2. Capability discovery: the current generator still receives source abstractions/capabilities and the proposed capability explicitly; it does not independently discover all useful combinations from the graph.
3. Recursive candidate promotion: no automatic conversion of an eligible candidate into a child PER entity, nor automatic parent-child authority relationship.
4. Graph-native execution: this increment does not yet persist the whole recursive plan as graph objects/events or expose it through MCP.
5. Cross-level semantic proof: the current aggregate is conservative (a contradiction rejects; indeterminacy or truncation prevents acceptance), but it does not prove that the chosen decomposition is semantically complete or that child outputs compose correctly.
6. Empirical generality: no benchmark yet establishes that this mechanism outperforms existing symbolic planners or agent frameworks.

## Required next increments

- Build a graph-backed decomposition proposer that can cite exact abstraction, capability, relation, rule, observation, and evidence references.
- Add an explicit composition operator with typed inputs, output contract, constraints, and provenance.
- Add a conservative aggregate evaluator: any missing/indeterminate child keeps the parent plan indeterminate; contradiction cannot be outvoted.
- Persist proposal plans and their revisions through the intellectual graph and PER RequestTransition, without granting candidates identity.
- Design a separate, explicit promotion operation for candidates that should become persistent PER entities. Promotion must revalidate the source snapshot and require PER authorization.
- Add tests for recursive cycles in semantic references, stale source versions, contradictory child candidates, retry/recovery, and process restart.

## Boundary with PER

ARKEA proposes and evaluates abstractions. PER alone grants persistent identity, validates authority and invariants, and commits evolution. No recursive depth, candidate fingerprint, graph relation, or intellectual assessment can bypass RequestTransition.

## Interpretation

The practical achievement is a bounded recursive proposal tree whose provenance and uncertainty remain inspectable. It is a first executable slice of Recursive Abstraction, not proof of a universal self-generating intelligence.
