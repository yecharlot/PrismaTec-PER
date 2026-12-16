# ARKEA Intellectual Graph 0.1 — Architecture Specification

## Status and scope

This document specifies the architecture and current implementation boundary for ARKEA's persistent intellectual graph. The semantic model, PER-backed append-only graph persistence, and reference imports from intellectual memory, ACIP, committed observations, and active inquiry are implemented on the research branch in PR #53. Read-only graph queries, graph MCP exposure, distributed synchronization, and autonomous evaluation remain future work.

The graph is not intended to be a generic graph database, a vector store, or a replacement for PER. It is ARKEA's semantic structure for relating intellectual objects while preserving their identity, version, provenance, uncertainty, and legitimate evolution.

## 1. Architectural purpose

ARKEA currently has distinct capabilities for reasoning, interpretation, rule/composition discovery, active inquiry, hypothesis reassessment, candidate abstraction generation, RIE engine contracts, ACIP contributions, and PER-backed intellectual memory.

The missing structure is a common, recoverable model that can answer:

- What does this abstraction currently know, and what remains uncertain?
- Which observations and evidence support or contradict a hypothesis?
- Which rules and engines were used to derive a conclusion?
- Which inquiries were generated from a hypothesis, and what observations answered them?
- Which abstractions and capabilities were composed into a candidate?
- Which validation assessments justify accepting, rejecting, or retaining an indeterminate result?
- Which changes were committed by PER, and which are merely proposals?

The intellectual graph must connect these elements without flattening their different meanings into generic nodes or treating every relationship as a fact about reality.

## 2. Separation of responsibilities

| Layer | Responsibility |
|---|---|
| Abstraction Recursion | Principle governing the creation and evolution of abstractions |
| ARKEA | Intellectual operations and semantic graph |
| Intellectual Graph | Typed relations among intellectual objects and their histories |
| PER | Identity continuity, persistence, recovery, custody, and authorized state transitions |
| RootCID | Stable identity of the PER entity/abstraction |
| Zyrion | Three-valued assessment of propositions and conditions |
| LISPAI | Future symbolic language for expressing and transforming abstractions and relations |

The graph must not implement a second persistence authority beside PER. It may construct a proposed graph delta, but only a PER-authorized transition can commit that delta as part of the abstraction's recoverable state.

## 3. Typed intellectual objects

The first graph version should recognize these object kinds:

1. **Abstraction** — a semantic description of an abstraction, including identity, nature, relations, capabilities, conditions, and limits.
2. **Observation** — an immutable recorded observation with its value, context, time, source declaration, and evidence references.
3. **Evidence reference** — a reference to an artifact or source. A CID establishes content integrity, not truth, authenticity, independence, or relevance.
4. **Hypothesis** — a revisable explanatory or compositional proposal with an explicit status and evidence context.
5. **Rule** — a declarative inference structure, including its premises, conclusion, conditions, and validation status.
6. **Derivation** — a specific inference result linked to the exact premises, rule version, engine version, RootCID, and observed entity version.
7. **Inquiry** — a question or observation request generated to discriminate among hypotheses or seek counterexamples.
8. **Experiment** — a planned or executed procedure, with protocol, inputs, budget, outputs, and result references. Planning is not execution.
9. **Validation assessment** — one assessment in a defined validation dimension, with assessor identity/declaration, criteria, outcome, and evidence.
10. **Intellectual engine** — a versioned RIE contract describing nature, inputs, outputs, capabilities, restrictions, and evidence.
11. **Abstraction candidate** — a proposed new abstraction with source abstractions, composed capabilities, constraints, and validation report.
12. **Contribution** — an externally submitted ACIP proposal with declared origin, claims, evidence references, evaluation, and disposition.
13. **Decision record** — a record of a governed decision, including the authority and exact PER transition that committed it.
14. **Inquiry consumption** — an immutable usage record linking one exact observation, the exact assessments selected, and the committed intellectual-memory reassessment that consumed it. It does not imply endorsement or truth.

A node is not a free-form text blob. Every kind has a typed payload and validation rules. Unknown extension kinds may be preserved as opaque references, but cannot participate in inference until a compatible semantic contract is registered.

## 4. Identity and version model

Each intellectual object has:

- a stable logical identifier within its owning abstraction;
- a kind;
- an immutable content version identified by canonical content digest/CID;
- a RootCID identifying the owning PER abstraction;
- an event that introduced or revised it;
- provenance and applicable constraints.

Logical identity and content version must remain distinct. Revising a hypothesis creates a new immutable version under the same logical hypothesis identity. It must not overwrite the prior version.

The owning abstraction's RootCID is not the identifier of every object inside it. Conversely, an object ID must not be treated as a PER RootCID or as authority.

For objects that are themselves independent PER entities, the graph may refer to their RootCID and observed version. It must not duplicate their authority or claim custody over them.

## 5. Typed relations

Relations are first-class, typed, versioned assertions. Initial relation vocabulary:

- `supports`
- `contradicts`
- `observed-in`
- `derived-from`
- `uses-rule`
- `executed-by-engine`
- `generated-in-response-to`
- `tests-hypothesis`
- `answers-inquiry`
- `composed-from`
- `requires-capability`
- `constrained-by`
- `assessed-by`
- `supersedes`
- `committed-by`
- `references-evidence`
- `belongs-to-abstraction`

Every relation must specify:
- relation type and direction;
- source and target object versions;
- owning RootCID;
- provenance;
- evidence references, where applicable;
- Zyrion value or explicit non-propositional status;
- validity scope/conditions;
- creation event and version.

Do not infer a relation merely because two objects coexist or share a text string. A relation can be Indeterminate. A relation's absence is not a False relation.

Some relations are naturally n-ary. For example, a derivation depends on multiple premises, one rule, one engine, and one evaluation context. Do not force such a relation into a set of pairwise edges that loses the joint condition. Represent it as a typed derivation object with explicit participants.

## 6. Three-valued validation remains independent

Graph structure must not collapse the three validation dimensions into a single score or majority vote.

Each validation assessment records its dimension, outcome, criteria, context, assessor, and evidence. The unifier produces a decision while preserving the underlying assessments and disagreements.

- Internal validation: coherence and consistency within the abstraction.
- Relational validation: compatibility with relevant abstractions, relations, and conditions.
- External validation: contrast with evidence, environment, or observable results.

The graph stores each assessment as a distinct object and links it to the proposition/candidate being assessed. A unified decision references the exact assessment versions it considered.

Zyrion Indeterminate must remain a first-class state. Missing observations do not create negative edges. Contradictory observations must remain visible rather than being overwritten by a later preferred conclusion.

## 7. Recursive abstraction and subgraphs

An abstraction may contain a graph describing its own intellectual structure and may refer to other abstraction graphs.

A candidate abstraction may be generated from capabilities of multiple source abstractions. The graph must preserve:
- source RootCIDs and observed versions;
- exact capability versions composed;
- generated candidate identity and version;
- inherited and newly introduced constraints;
- provenance paths;
- validation records;
- parent/child or source/derived relations without implying permanent dependency.

A child abstraction can evolve independently after creation. Provenance is not ownership, and origin is not continuing authority.

The first implementation should use graph partitions scoped by owning RootCID. Cross-abstraction links are explicit references to external RootCIDs and versions. No global graph service is required.

## 8. Event and snapshot model through PER

The intellectual graph has two representations:

1. **Immutable event history** — records additions, revisions, relation assertions, assessments, and governed decisions.
2. **Recoverable graph projection** — the current materialized view reconstructed from the committed event head.

Events are content-addressed blocks. The PER entity manifest points to the committed graph-event head and count. A block written before a failed PER transition is an orphan and is not committed intellectual state.

A graph event must include:
- schema version;
- event ID derived deterministically from canonical semantic content;
- previous event ID and CID;
- owning RootCID;
- event kind;
- affected object IDs and versions;
- payload or immutable payload reference;
- provenance;
- event sequence number.

The graph projection is a cache/reconstruction product, not an independent authority. It must be reproducible from the committed event chain.

### Generic artifact integration

Prefer a generic PER mechanism for attaching immutable content/artifact references to a transition over teaching the PER runtime ARKEA-specific node or edge formats.

The runtime should know that a transition commits references to content-addressed artifacts and validate the generic reference contract. ARKEA interprets the referenced payload schema. This keeps PER independent of any one intellectual application.

Before implementation, inspect existing PER transition and synchronization contracts. Do not introduce an ARKEA-specific replication shortcut. If generic artifact references are not yet supported by PER, specify that as a separate runtime prerequisite rather than silently coupling runtime internals to ARKEA.

## 9. Deterministic recovery and integrity

Recovery must verify:
- event-chain continuity and event count;
- canonical event digest and content CID;
- owning RootCID and schema compatibility;
- object identity/version progression;
- relation endpoint existence or explicit external-reference status;
- provenance and evidence-reference consistency;
- no duplicate logical object version;
- no impossible revision or supersession order;
- all derivations refer to exact rule, engine, premise, and entity versions;
- all validation decisions refer to the exact assessments they unified;
- all committed decisions have a corresponding authorized PER transition.

Recovery must rebuild the same object versions, relations, pending inquiries, pending observations, hypothesis revisions, and validation histories from the same committed event chain.

Unknown future event types must fail closed for semantic operations. A forward-compatible reader may preserve an opaque event only if it can prove chain integrity and avoid interpreting it as known semantics.

## 10. Query and reasoning boundary

The graph is a structured substrate for ARKEA operations, not an automatic truth engine.

Initial query operations should be read-only and deterministic:
- retrieve object by logical ID and version;
- traverse selected relation types with explicit depth and result limits;
- retrieve support and contradiction paths for a hypothesis;
- retrieve derivation provenance;
- list pending inquiries and observations;
- retrieve candidate abstraction lineage;
- retrieve validation history and unresolved disagreement.

A query result must distinguish:
- directly recorded observation;
- derived conclusion;
- hypothesis;
- external claim;
- validation assessment;
- missing/unknown information.

Only explicitly registered reasoning rules may derive new relations. Traversal alone must never upgrade a hypothesis to a fact. Graph queries must enforce depth, node-count, byte, and time limits.

## 11. MCP boundary

The first graph MCP surface should be read-only:
- `arkea.graph.describe`
- `arkea.graph.get_object`
- `arkea.graph.query`
- `arkea.graph.trace_provenance`
- `arkea.graph.pending_inquiries`

Names are provisional and must be checked against existing tool names before implementation.

MCP clients may request interpretation, reasoning, discovery, and graph queries. They must not be able to set the trusted actor, supply their own favorable assessments, commit a PER transition, alter custody, or grant authority.

Write operations remain host-side APIs guarded by PER actor/capability and explicit validation. A future MCP write interface would require a separately reviewed authorization model and must not be inferred from the existence of read tools.

## 12. Resource limits and lifecycle

Every traversal and replay must be bounded. Initial limits should be conservative and configurable:
- maximum event bytes;
- maximum total events replayed;
- maximum objects returned per query;
- maximum traversal depth;
- maximum relation fan-out;
- maximum evidence references per object;
- maximum payload bytes per object.

Limit exhaustion must return an explicit incomplete/truncated result or a clear error. It must never silently imply that no further relations exist.

Compaction may create a verified snapshot, but it must not delete or rewrite immutable event history until PER has a separately validated retention/archival contract. Snapshot identity must commit to the exact event head it represents.

## 13. Migration and compatibility

The current intellectual-memory adapter and ACIP persistence use their own manifests/event streams. Do not merge them by rewriting existing blocks.

The graph can initially reference their committed event heads and object identities as external typed substreams. A later migration may introduce a unified graph event stream with explicit import/reference events. Every import must preserve original CIDs, source RootCID, source schema version, and provenance.

The PER-backed active-inquiry stream now supports multiple independently identified observations, separate semantic and provenance assessments, three caller-supplied validation perspectives, and explicit consumption references to already committed hypothesis revisions. The graph import projects committed inquiry plans, observations, assessment records, and consumption records as immutable typed objects with source-event provenance. Consumption imports are cross-checked against the intellectual-memory stream before projection. These implementations do not yet provide inquiry disposition, autonomous validation, or graph-native lifecycle scheduling.

### Implemented active-inquiry projection slice

The research branch adds `ImportActiveInquiry`, which requires the inquiry memory and intellectual memory to share the graph owner's RootCID. It verifies all persisted consumption links against committed intellectual revisions before constructing a graph delta.

The projection creates:
- an `inquiry` object for each committed plan question, with a new immutable version for explicit closed/cancelled/expired disposition;
- an `observation` object for each committed observation receipt;
- a distinct `validation-assessment` object for semantic, provenance, and each internal/relational/external assessment;
- an `inquiry-consumption` object for each explicit consumption event;
- evidence-reference objects for source events, including the exact intellectual revision used by a consumption event.

Each projected object preserves source EventID/CID and links to its source-event evidence object. Consumption provenance also links the exact observation, exact selected assessment objects, and the committed reassessment event. The import is incremental and idempotent; graph state is committed only through the existing PER graph transition. Unknown inquiry event kinds fail closed. Legacy `inquiry.answered` events remain readable and project an answered inquiry version; receipt of a modern multi-observation does not close the inquiry. Modern inquiry disposition is a separate committed event, persists its reason, and prevents later receipts without rewriting earlier inquiry versions.

The graph stores a projection, not a second authority. The inquiry and intellectual-memory event streams remain authoritative for their own records. A content CID preserves integrity/reference, not authenticity or semantic truth. Caller-supplied assessor labels and values are not independently authenticated or executed by an autonomous evaluator.

## 14. Phased implementation

### Phase A — semantic model and pure validation
- Define typed object and relation contracts.
- Canonicalize IDs and versions.
- Validate relation endpoints, provenance, and schema.
- Add deterministic in-memory graph projection.
- Add tests for contradiction, indeterminacy, missing endpoints, and n-ary derivations.

### Phase B — event persistence through PER
- Define graph event schema and manifest version.
- Store immutable graph events in the configured content-addressed store.
- Commit graph head only through PER-authorized transition.
- Recover and verify deterministic projection.
- Test interrupted writes, unauthorized actors, tampering, and restart recovery.

### Phase C — integration with existing ARKEA capabilities
- Link observations and hypothesis revisions from intellectual memory.
- Link ACIP contributions and evaluations.
- Link active inquiries, experiment records, RIE descriptors, derivations, and abstraction candidates. (Active inquiry plans, observations, assessments, and consumption are now projected; experiment/RIE/derivation/candidate imports remain pending.)
- Preserve source stream CIDs and do not duplicate their authority.

### Phase D — read-only MCP and bounded query
- Expose graph inspection and provenance traversal.
- Test limits, deterministic output, and refusal of unauthorized writes.
- Keep stdio under host control; no direct untrusted network exposure.

### Phase E — cross-abstraction references and synchronization
- Use generic PER artifact references and existing synchronization mechanisms.
- Verify that a second process/node can recover the graph only from legitimately available content and authorized PER history.
- Do not claim cross-node availability until integration tests prove it.

## 15. Acceptance criteria

The first complete implementation is acceptable only if:

1. A new process recovers an identical graph projection from the committed PER head.
2. Every object and relation has stable identity and immutable versions.
3. Contradictions and Indeterminate states survive restart and query.
4. Derivations are traceable to exact premises, rule, engine, RootCID, and version.
5. Hypothesis revisions preserve earlier versions and their evidence context.
6. Pending observations and inquiries remain distinct from consumed/answered items; terminal inquiry disposition is explicit and recoverable.
7. Abstraction candidates preserve source lineage without acquiring source authority.
8. External claims never become evidence merely by entering ACIP.
9. CID integrity is never described as proof of truth or authenticity.
10. A failed PER transition cannot make an event visible as committed state.
11. An unauthorized actor cannot change the graph head.
12. Queries are bounded and deterministic.
13. Existing v1 intellectual-memory and ACIP histories remain readable without rewriting their immutable blocks.
14. No cross-node replication claim is made until the generic PER artifact/sync path is implemented and tested.

## 16. Explicit non-goals

This specification does not claim:
- general intelligence or human-level understanding;
- arbitrary rule induction;
- automatic truth discovery;
- causal inference from correlation;
- autonomous experiment execution;
- automatic trust in models, reviewers, or evidence sources;
- consensus or automatic distributed fork resolution;
- universal network discovery or replication;
- a general graph database product;
- that the intellectual graph itself grants identity, custody, or authority.

## Central acceptance question

Can another process recover the same intellectual structure—including its observations, contradictions, hypotheses, derivations, engines, inquiries, and abstraction lineage—and continue its legitimate evolution through PER without changing its identity, losing provenance, or inventing authority?


## Phase A implementation note

The initial executable semantic model is being introduced separately from this architecture specification:

- `arkea/graph_model.go` defines owner-scoped intellectual objects, typed versioned relations, explicit external references, and n-ary derivation participants.
- Object content digests are deterministic SHA-256 integrity checks. They do not authenticate an origin or prove a proposition.
- `IntellectualGraph.Validate` checks local endpoint resolution, provenance references, schema/owner consistency, relation semantics, and derivation participant requirements.
- `IntellectualGraph.CanonicalJSON` produces a stable ordering for graph collections.
- The model is pure and in-memory. It does not persist events, commit PER transitions, expose MCP graph tools, replicate across nodes, or autonomously establish truth.
- A missing relation remains absent; it is not converted into a False assertion. Propositional relations preserve True, False, and Indeterminate independently.

- The semantic validator rejects unknown object kinds, kind changes across versions of one logical object, duplicate evidence/scope references, duplicate derivation participants, and participant roles whose referenced object kinds do not match.
- Derivations require at least two premises and exactly one rule; an engine and a conclusion are optional but unique when present. External participants are limited to premises because local semantics cannot verify the type of a remote object without resolving that abstraction's graph.


### Phase A — relation endpoint contracts

The executable validator now checks endpoint kinds and direction for the relation types whose meanings are unambiguous in schema v1:

- `uses-rule`: derivation → rule.
- `executed-by-engine`: derivation → intellectual engine.
- `tests-hypothesis`: inquiry/experiment → hypothesis.
- `answers-inquiry`: observation/experiment → inquiry.
- `assessed-by`: any assessed object → validation assessment.
- `references-evidence`: source object → evidence reference.
- `belongs-to-abstraction`: member object → abstraction.
- `observed-in`: observation → experiment/abstraction.
- `composed-from`: abstraction candidate → abstraction/abstraction candidate.
- `generated-in-response-to`: hypothesis/abstraction candidate → inquiry.
- `committed-by`: governed object → decision record.
- `supersedes`: newer immutable version → older version of the same logical object and kind.

When either endpoint is explicitly external, the local graph validates the external reference contract but does not guess the remote endpoint kind. The following relations remain endpoint-type-flexible in v1 because their semantic contracts are intentionally broader or need a dedicated capability object/stronger domain definition: `supports`, `contradicts`, `derived-from`, `requires-capability`, and `constrained-by`. In particular, v1 has no standalone Capability object kind, so `requires-capability` must not pretend an intellectual engine or abstraction is itself a capability.

These checks validate graph structure and direction only. They do not establish that a relation is true, that evidence is authentic, or that a decision has legitimate PER authority. Propositional truth remains represented independently through Zyrion; structural relations remain explicitly non-propositional.


## Phase B implementation note — initial PER-backed append-only graph history

The first persistence slice is implemented in `arkea/graph_persistence.go`:

- `PERIntellectualGraph` appends immutable `graph.delta.appended` events. Each delta may add object versions, relation versions, and n-ary derivations; it cannot overwrite or delete prior versions.
- Each event carries the owning RootCID, monotonic sequence, previous event ID/CID, timestamp, and canonicalized delta. Its semantic EventID is SHA-256 over the event payload; the block is stored through PER's `IPFSStore` and receives a CIDv1.
- The current graph manifest contains only schema version, committed head CID, and event count. It is written into the owning entity's PER state by `RequestTransition()` using the configured actor and capability.
- A block written before a rejected PER transition remains unreachable from the committed manifest and is not part of the recoverable graph.
- Recovery follows the committed head backwards, verifies each block CID and EventID, validates event sequence and previous links, then replays every delta in order. The graph projection is semantically validated after each event, not only at the final head.
- Resource limits are explicit: 8,192 events and 16 MiB per event. A stale expected PER version is rejected.
- Tests cover multi-event append, restart through `RecoverEntity`, identical canonical graph reconstruction, unauthorized commit rejection, stale versions, and invalid deltas.

This slice reuses existing PER state and the generic `IPFSStore` content-block API; it adds no ARKEA-specific persistence mechanism to the runtime. The local Pebble-backed store remains local storage: this implementation does not yet prove cross-node graph synchronization or global availability. It also does not yet expose graph MCP read tools, integrate the intellectual-memory/ACIP/observation streams, implement compaction, or commit a graph-specific decision authority. Those remain later integration steps.

### Phase C implementation note — source-stream imports

The initial graph integration adapter is implemented in `arkea/graph_integration.go`:

- `ImportIntellectualMemory` reads the validated committed intellectual-memory event chain and projects each hypothesis revision into an immutable graph object.
- `ImportACIP` reads the validated ACIP event chain and projects each contribution lifecycle version into an immutable graph object.
- Each imported source event is represented by a graph evidence-reference object containing its source stream, source RootCID, EventID, EventCID, kind, and timestamp. The semantic hypothesis/contribution object points to that reference through provenance and retains the source EventCID.
- ACIP registry ownership and contribution parent ownership remain distinct. The graph is scoped to the contribution's parent RootCID; the ACIP source event records the registry RootCID rather than pretending the registry and target abstraction are the same entity.
- Imports are idempotent by source EventID. Re-importing already represented events appends no graph event. New imports append one graph delta through the existing PER-authorized transition.
- Imported claims remain claims. An event CID identifies the source record and supports integrity/provenance checks; it does not authenticate the external origin or establish the truth of its claims.
- The source intellectual-memory and ACIP event streams remain authoritative for their own schemas and histories. The graph references them; it does not rewrite their immutable blocks or acquire their authority.

Tests cover import of a hypothesis revision, ACIP receipt/evaluation versions, provenance links, and idempotent re-import. This is a local, same-store integration slice only. It does not yet integrate observations, active inquiries, RIE engine descriptors, derivations, candidates, or cross-node synchronization. Those remain open Phase C work.


### Phase C implementation note — committed observation projection

arkea/graph_observation_import.go adds PERIntellectualGraph.ImportCommittedObservations:

- It reads the validated committed intellectual-memory event chain and selects only observations embedded in committed hypothesis.revised reassessment records.
- Each observation becomes its own immutable GraphObjectObservation with the original statement, Zyrion value, hypothesis identity/revision, source EventID/CID, and stable observation index.
- Every projected observation points through provenance to a graph evidence-reference object for the exact source event and retains the observation's evidence CIDs.
- The import is incremental and idempotent. A repeated import appends no graph event.
- It does not import facts that exist only in a transient reasoning request, nor questions from a transient ActiveInquiryPlan. It does not reinterpret a question as an observation.
- The memory event stream remains authoritative; the graph is a provenance-preserving projection. CID integrity is not proof of truth or source authenticity.

The corresponding test verifies that a pure active-inquiry plan produces no graph mutation, while a committed reassessment observation is imported with its source revision, Zyrion value, evidence, and provenance. It also verifies idempotent re-import.

Active inquiry plans remain pure, deterministic calculations at this point. The graph schema has GraphObjectInquiry, but no PER-backed inquiry event stream or commit API yet exists. Persisting pending questions, their lifecycle, and answered/expired states is a separate implementation requirement before they can be described as durable inquiries. The PR #51 accumulated-observation semantics remain relevant to that lifecycle and must be reconciled before claiming pending/consumed correctness.


### Phase D — PER-backed active inquiry lifecycle (initial implementation)

`arkea/active_inquiry_per.go` introduces `PERActiveInquiryMemory`, a durable lifecycle for generated questions:

- `CommitPlan` commits a bounded, non-truncated `ActiveInquiryPlan` as one immutable event. Each question becomes a `pending` record with its deterministic question ID, plan ID, and opening event provenance.
- `RecordObservation` accepts an observation only for an existing pending question and only when its statement exactly matches the requested target. `True`, `False`, and `Indeterminate` are preserved as distinct Zyrion values.
- An answer is a separate immutable event. A second answer or an answer for a different target is rejected.
- The event chain is content-addressed and becomes recoverable only after the authorized PER `RequestTransition` commits the new manifest head. Reopening a new memory handle replays and validates the chain.
- A truncated plan is rejected rather than silently persisting an incomplete research agenda.

Tests cover pending state, answer transition, indeterminate preservation, target mismatch, duplicate answer rejection, stale entity versions, truncated plans, and recovery from the committed PER head.

This is a first local persistence contract, not yet a full research scheduler: it does not dispatch questions to external observers, define timeout/expiry or cancellation, or automatically reassess hypotheses after an answer. It does not yet project inquiry lifecycle events into the intellectual graph; that is the next integration step. Event CIDs establish content integrity, not the truth or authenticity of an observation.
