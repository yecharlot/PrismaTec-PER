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


## Typed composition verification and persistence 0.3

The recursive proposal path now has a separate, explicit composition contract.

- Child capabilities now declare typed input/output ports in the versioned `Abstraction.CapabilityInterfaces` schema. `GraphCompositionContractFromProposal` imports those ports from the exact source abstraction versions; the parent boundary and bindings remain explicit inputs.
- A binding connects a parent input or child output to a child input or parent output.
- The verifier checks declared port existence, exact data-type compatibility, required input/output coverage, single-driver constraints, dependency cycles, and preservation of required constraint IDs.
- Missing coverage or missing preserved constraints remains Zyrion Indeterminate.
- Incompatible types, multiple drivers, and dependency cycles are Zyrion False.
- `ValidateGraphCompositionForProposal` binds the contract to the exact proposed parent capability ID, child capability IDs, source RootCID/object/version references, and immutable port declarations. A contract cannot substitute unrelated children or rewrite a source interface.
- `EvaluateGraphRecursiveCandidatesWithComposition` makes this structural check a gate before independently assessed candidate generation. A missing contract cannot pass.
- `PersistGraphCompositionAssessment` recomputes the assessment, verifies that the exact proposal object was already committed, and persists the full contract plus result as a validation graph object and an `assessed-by` relation through PER. Repeated persistence is idempotent.

### Deliberate boundary

The typed port schema is currently supplied explicitly by the caller. Existing capability descriptions/contracts are still free text; ARKEA does not yet infer reliable machine-readable ports from those descriptions. Therefore, a Zyrion True composition result establishes only that the supplied interface contract is structurally complete and well-typed. It does not prove that the child implementations perform their advertised semantics, that the composition solves the original need, or that the contract itself is truthful. Those require independently grounded evidence and validation.

### Next implementation steps

1. Promote input/output ports into the canonical capability schema so source interfaces are retrieved from immutable abstraction versions rather than re-entered by callers.
2. Add a typed parent output contract to the structured need and derive composition boundaries from it.
3. Add graph-native derivation records linking the child outputs, composition rule, evidence, and parent candidate.
4. Persist independent semantic assessments separately from structural contract validation.
5. Add adversarial tests for disconnected components, irrelevant but type-compatible wiring, contract spoofing, stale source versions, and resource-bound behavior.
6. Expose read-only composition planning through MCP; keep persistence and any candidate promotion behind explicit local approval and PER authorization.

This increment turns recursive composition from a text-level proposal into a typed, inspectable, persistable structural contract. It remains a bounded mechanism, not general autonomous semantic understanding.


## MCP read-only recursive planning 0.4

The recursive graph planner is exposed as the MCP tool
`arkea.plan_recursive_abstraction`.

- The tool accepts a structured `IntellectualNeed` and bounded
  `GraphRecursiveDecompositionOptions`.
- The MCP caller does not supply a RootCID, PER entity version, graph owner,
  or authority context. A trusted local `PERRecursiveDecompositionPlanner`
  obtains identity and snapshot from its configured entity, loads the graph
  locally, and rejects a graph whose RootCID does not match that entity.
- The planner invokes the bounded graph decomposition path against that
  locally resolved identity/version boundary.
- If no trusted local planner is configured, the tool fails closed.
- Incomplete needs are rejected before planning. Results may include
  provisional proposals, unresolved frontiers, and truncation information.
- The MCP operation is read-only: it does not persist plans, promote
  candidates, create PER entities, grant capabilities, execute external tools,
  or commit transitions. Persistence remains a separate local operation
  governed by the PER transition path.

### Verification

MCP server tests cover tool registration, fail-closed behavior when the
trusted planner is absent, forwarding of structured need/options to the
configured planner, result propagation, and rejection of incomplete needs.
The concrete planner checks local graph ownership against the configured
PER entity identity before planning.

CI for the corresponding implementation head passed formatting, module graph
synchronization, `go vet`, the PER provider command, `go test ./...`,
repeated ARKEA graph inquiry/evidence projection/persistent-agent simulator/
network-assistance regressions, and the Go race detector.

### Remaining limits

The endpoint does not make the planner semantically autonomous. The structured
need and typed composition boundaries still have caller-supplied parts;
lexical matching remains retrieval rather than proof. It does not establish
general natural-language understanding, autonomous rule induction, semantic
correctness, or safe candidate promotion. The concrete PER-backed adapter's
ownership check is implemented; a dedicated end-to-end test using a real
recovered PER entity and graph remains desirable.
