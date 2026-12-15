# ARKEA — Active Inquiry and Observation Lifecycle 01

Status: evolving architecture specification. Multi-observation receipt, semantic/provenance assessment, three-perspective validation, explicit consumption linked to committed PER reassessments, terminal inquiry disposition, and graph projection are implemented on the research branch. Autonomous validation criteria, scheduling, and external dispatch remain future work.

## 1. Purpose

An active inquiry is not a one-shot question/answer slot. It is a persistent research process owned by an abstraction and committed through PER. It must preserve the distinction between receiving information, assessing it, authenticating its declared origin, using it in intellectual revision, and deciding that an inquiry is complete.

The graph is a semantic projection of the authoritative PER event streams. It must not become a second persistence authority.

## 2. Non-equivalent stages

The lifecycle separates these facts:

1. **Inquiry committed** — a bounded question and its rationale were authorized and persisted.
2. **Observation received** — a submitted observation was accepted as a record. Receipt says nothing about truth.
3. **Assessment recorded** — ARKEA evaluated the observation against explicit criteria and context. The result may be True, False, or Indeterminate where the assessed proposition is ternary.
4. **Origin/provenance assessed** — the declared source, custody, signature, independence, and evidence references were checked to the extent supported by available mechanisms. This assessment is separate from semantic truth.
5. **Observation consumed** — a specific observation was explicitly included in a particular reassessment event. Consumption is a usage fact, not an endorsement.
6. **Hypothesis revised** — a new immutable hypothesis revision was committed, with links to the exact assessments and observations used.
7. **Inquiry dispositioned** — the inquiry was explicitly closed, cancelled, expired, or left open. An answer alone must not silently close it.

No stage may be inferred merely from the existence of a later stage. In particular, receipt is not assessment, assessment is not authentication, and consumption is not acceptance.

## 3. Event model

The durable stream should use append-only, owner-scoped events. Candidate event kinds:

- `inquiry.plan.committed`
- `inquiry.observation.received`
- `inquiry.observation.assessed`
- `inquiry.provenance.assessed`
- `inquiry.observation.consumed`
- `inquiry.hypothesis.reassessed` (or an explicit reference to the existing intellectual-memory reassessment event)
- `inquiry.dispositioned`

Each event must retain the owning RootCID, stable inquiry/question ID, event ID and CID, sequence, previous-event reference, timestamp, schema version, and exact source references. Every event becomes recoverable only after the corresponding PER-authorized manifest transition succeeds. An unreferenced content block is an orphan, not committed intellectual state.

Event sequence and hypothesis revision sequence are different domains. Receiving a second observation must not increment a hypothesis revision. Reassessing a hypothesis must not rewrite the observation-receipt history.

## 4. Observation identity and multiplicity

The research branch supports multiple independently identified observations for one inquiry, each with its own immutable receipt event. Idempotency is based on the stable observation ID, declared source ID, and canonical content, not on statement text alone. Two independent observers may report the same statement; they are not automatically duplicates.

A repeated delivery of the same observation identity and same content is idempotent. Reuse of the same identity with different content, or reuse by a different declared source, is a conflict and fails closed. The system preserves observer/source declarations without treating a PeerID or transport identity as semantic authority.

## 5. Assessment semantics

An assessment is a separate immutable record that identifies:

- the exact observation version being assessed;
- the proposition and context under assessment;
- the assessment method/criteria and their version;
- the assessor or engine declaration and its capability context;
- the result, including Zyrion Indeterminate where applicable;
- evidence and provenance references;
- limitations and unresolved checks.

A Zyrion value is not a substitute for a provenance verdict. A semantically True observation can have unauthenticated origin; an authenticated record can contain a False proposition. Neither dimension should overwrite the other.

The existing three validation perspectives—internal, relational, and external—must remain separately inspectable. A future aggregate decision may combine them under an explicit policy, but must not hide disagreement or convert missing evidence into False.

## 5.1 Implemented assessment slice

The current research branch implements two independent append-only assessment event kinds:

- `inquiry.observation.assessed`: a ternary semantic assessment of a previously received observation.
- `inquiry.provenance.assessed`: a separate ternary assessment of the declared origin/custody evidence.

Each record includes a stable evaluation ID, declared assessor ID, Zyrion value, rationale, evidence references, event ID, and event CID. Re-delivery with the same evaluation identity and canonical content is idempotent; reusing the identity with different content fails closed. Replay verifies that the referenced observation exists and that the evaluation identity is unique in its respective assessment stream.

These records are caller-supplied evaluations. This increment does not autonomously establish truth, authenticate an assessor, execute a validation method, or implement the three separate internal/relational/external validation perspectives. The declared assessor ID is metadata, not cryptographic identity or authority. The semantic assessment does not rewrite the received observation, and provenance assessment does not overwrite semantic truth.

## 5.2 Implemented three-perspective validation slice

The research branch now supports a third event kind, `inquiry.observation.perspective.assessed`, with one explicit dimension per record:

- `internal`: consistency with the abstraction's own committed model and constraints;
- `relational`: consistency with other abstractions and declared relationships;
- `external`: correspondence with evidence supplied from the environment.

Each perspective record is append-only and carries its own evaluation ID, declared assessor, ternary value, rationale, evidence references, and event provenance. These records are distinct from the existing semantic assessment and the separate provenance assessment. They do not overwrite the received fact.

The deterministic synthesis is deliberately conservative. Each dimension is Indeterminate when it has no assessment, contains Indeterminate, or contains conflicting values. The unified result is True or False only when all three dimensions are present, each dimension is internally consistent, and all three agree on the same definite value. Any missing dimension, Indeterminate result, or disagreement produces unified Indeterminate. No majority vote or opaque score is used. The synthesis is a projection over committed records, not a separately authoritative event.

This implementation persists caller-supplied evaluations; it does not yet implement autonomous criteria execution, assessor authentication, or a mechanism that independently discovers whether a source is trustworthy.

## 6. Consumption and hypothesis revision

Consumption must be explicit and scoped to one committed reassessment. The event identifies the exact observation and assessment versions used, the hypothesis identity and prior revision, the resulting revision (if any), and the PER event that committed the change.

An observation may be received and assessed without being consumed. A reassessment may conclude that no hypothesis revision is justified; in that case the observation remains recorded and assessed but is not silently discarded. If the same observation is used by a later reassessment, the later use must be represented as a distinct consumption reference rather than mutating the earlier event.

A revision must preserve its complete premise set and provenance. It must not claim that every received observation supports the revised hypothesis; counterevidence and Indeterminate results remain first-class.

### 6.1 Implemented consumption slice

The research branch implements `inquiry.observation.consumed`. The commit API requires a reference to an already committed `hypothesis.revised` event in the same RootCID-owned intellectual memory. It verifies that the revision contains the exact received observation fact and records the revision EventID/CID, hypothesis ID/revision, and the exact evaluation IDs used.

Consumption requires a selected semantic assessment plus selected internal, relational, and external perspective assessments. Provenance assessments may also be named, but they remain a separate dimension. An observation cannot be consumed merely because it was received or assessed. Re-delivery of the same observation/reassessment/evaluation set is idempotent; conflicting reuse fails closed.

`VerifyConsumptionLinks` cross-checks the persisted inquiry consumption events against the intellectual revision stream after recovery. The inquiry stream stores references; it does not acquire authority to modify the intellectual revision. A revision that was not committed, belongs to another RootCID, or does not contain the exact observation cannot be consumed.

This increment does not yet create consumption events for unchanged reassessments, because the existing intellectual-memory contract persists only changed hypothesis revisions. It also does not yet project consumption into the intellectual graph.

## 7. Inquiry disposition

Pending is not the same as unanswered forever. The lifecycle needs explicit terminal or non-terminal dispositions:

- pending (open): more observations may arrive;
- closed: no further observations are accepted under this inquiry identity;
- cancelled: the inquiry was intentionally withdrawn;
- expired: its declared validity window ended.
- answered: retained only for backward compatibility with the legacy single-answer event.

The research branch implements `inquiry.dispositioned` and the `DispositionInquiry` API for closed, cancelled, and expired states. A disposition requires a non-empty reason and is committed through PER. Repeating the same disposition and reason is idempotent; changing the terminal state or reason conflicts. Once dispositioned, further observation receipt, assessment, or consumption fails closed. Expiry is not inferred from wall-clock time; an authorized caller must explicitly commit it. Reopening requires a new inquiry identity or an explicitly versioned successor and never erases history.

## 8. Intellectual graph projection

The research branch implements `ImportActiveInquiry` and projects each committed stage as immutable, typed objects:

- inquiry plan/question → `GraphObjectInquiry`;
- receipt → `GraphObjectObservation` plus a source-event evidence reference;
- assessment → `GraphObjectValidation`;
- provenance assessment → a distinct validation object with provenance-focused criteria;
- consumption → an immutable usage/derivation object or typed relation to the exact observation and assessment versions;
- hypothesis revision → `GraphObjectHypothesis` version linked to the reassessment event;
- disposition → a new inquiry object version retaining the disposition reason and source event.

Do not overwrite a pending inquiry object when an answer arrives. Preserve the pending version and append a later version or lifecycle event. The graph import is incremental and idempotent by source event identity, retains the source stream RootCID, and never acquires authority over the source stream. The import validates consumption references against the committed intellectual-memory stream before projecting them.

Graph references to observations and evidence must preserve the distinction between source CID integrity and source authenticity. A CID alone is not proof of truth, identity, independence, or relevance.

## 9. Recovery and failure rules

Replay must validate content address, event identity, owner RootCID, sequence, previous-event linkage, schema, legal lifecycle transition, and all required references. Invalid or incomplete histories fail closed; they must not be partially presented as authoritative current state.

A successful content-block write followed by a rejected PER transition leaves an orphan. A stale entity version must reject the commit. Retrying the same logical operation must either return the already committed result or safely retry without duplicating the event.

Bounds are mandatory for event size, observations per inquiry, evidence references, and replay work. Exceeding a bound must be explicit; silent truncation is forbidden.

## 10. Implementation sequence

1. Reconcile this contract with the accumulated-observation semantics in PR #51.
2. Repair formatting and complete CI for the PER-backed inquiry memory. (Verified on the research branch.)
3. Extend the event model from one answer to multiple independently identified observation receipts. (Implemented with legacy replay compatibility.)
4. Add separate semantic and provenance assessment records. (Implemented on the research branch as caller-supplied ternary records.)
5. Persist internal, relational, and external perspective assessments with conservative ternary synthesis. (Implemented on the research branch; autonomous criteria execution remains pending.)
6. Add explicit consumption references tied to reassessment commits. (Implemented with cross-stream verification after PER entity recovery.)
7. Integrate the complete lifecycle into the graph with recovery and idempotency tests. (Implemented for plans, receipts, assessments, consumption, and terminal disposition.)
8. Next, consider observer dispatch, MCP transport, a policy-controlled expiry scheduler, and automated reassessment.

## 11. Non-goals for this increment

This specification does not implement a scheduler, external observer dispatch, a remote MCP client, distributed consensus, global synchronization, automatic trust, or automatic truth determination. It does not authorize an external MCP participant to commit changes to another abstraction. All durable evolution remains subject to PER authority.
