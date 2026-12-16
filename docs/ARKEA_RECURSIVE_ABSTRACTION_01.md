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
- Persist proposal plans and their revisions through the intellectual graph and PER RequestTransition, without granting candidates identity.
- Design a separate, explicit promotion operation for candidates that should become persistent PER entities. Promotion must revalidate the source snapshot and require PER authorization.
- Add tests for recursive cycles in semantic references, stale source versions, contradictory child candidates, retry/recovery, and process restart.

## Boundary with PER

ARKEA proposes and evaluates abstractions. PER alone grants persistent identity, validates authority and invariants, and commits evolution. No recursive depth, candidate fingerprint, graph relation, or intellectual assessment can bypass RequestTransition.

## Interpretation

The practical achievement is bounded graph-backed retrieval, recursive proposal expansion, and independent validation while provenance and uncertainty remain inspectable. It is an executable slice of Recursive Abstraction, not proof of a universal self-generating intelligence.


## Graph-backed recursive discovery 0.2

The next increment adds a bounded retrieval and expansion path over the existing intellectual graph.

- `DiscoverGraphDecompositions` reads versioned `GraphObjectAbstraction` objects whose payload is the versioned `Abstraction` contract and which carry evidence references.
- It indexes their declared capabilities and retrieves pairs with lexical overlap against the structured need.
- Every match carries the exact graph object reference, source abstraction version, capability contract, matched terms, and evidence CIDs.
- A proposal includes two child needs, a provisional composition descriptor, and terms that remain uncovered.
- `BuildCandidateRequest` converts a proposal into the existing generator input. It accepts assessments only from the caller; no truth or failure classification is fabricated.
- `PlanGraphRecursiveDecompositions` recursively repeats retrieval for child needs, avoids reusing the same source capability along a branch, and enforces depth/node/candidate budgets.
- `EvaluateGraphRecursiveCandidates` runs the existing three-dimensional candidate validation for proposals for which independent assessments are supplied. Missing assessments and unresolved/deferred leaves remain Indeterminate; contradictions remain False.\n- `PersistGraphRecursiveDecomposition` appends candidate proposal objects, typed `composed-from` source relations, and parent-to-child `decomposes-into` relations through `PERIntellectualGraph.Commit`; repeated persistence of the same plan is idempotent.

### Retrieval boundary

The current matching operator is deterministic lexical retrieval over capability descriptions/contracts and the need's problem/outcome/context. It is not semantic understanding, rule induction, or a natural-language decomposition model. Its score ranks candidate retrieval only; it does not certify relevance. Uncovered terms are explicitly retained.

### Current graph schema contract

For this discovery path, an abstraction graph object's JSON payload must decode to an `Abstraction` value. Objects without evidence CIDs are excluded. Malformed abstraction payloads fail closed rather than being silently ignored. This is a typed interpretation contract for the new path, not a claim that every historical abstraction object already uses this payload shape.

### Remaining work

1. Add semantic matching based on typed graph relations and explicit rule/derivation evidence, not lexical overlap alone.
2. Prove parent/child composition contracts: show that the children jointly cover the parent's required outcome and constraints.
3. Persist recursive plans, candidates, assessments, and revisions as graph objects/deltas through PER.
4. Add MCP exposure with read-only planning first, then a separate locally approved persistence action.
5. Connect bounded natural-language parsing to structured needs, with ambiguity and unsupported intent remaining Indeterminate.
6. Add benchmark corpora and adversarial tests for misleading lexical overlap, missing provenance, stale versions, and graph-scale performance.

This increment demonstrates autonomous bounded graph retrieval and recursive proposal expansion from structured needs. It does not demonstrate general autonomous abstraction discovery from arbitrary natural language.
