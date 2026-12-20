# ARKEA — Graph-Driven Active Inquiry 01

Status: first executable integration slice on the research branch.

## Purpose

Connect the committed intellectual graph to the existing bounded active-inquiry planner. This avoids creating a second planner and makes the graph the source of the hypotheses being investigated.

## Implemented

- Loads and validates one committed IntellectualGraph snapshot.
- Selects the latest graph version of each hypothesis object.
- Requires each supplied composition hypothesis to match the exact payload stored as memory-hypothesis:<candidate-id>.
- Requires every premise fact to carry evidence references already represented by graph objects.
- Runs the existing PlanActiveInquiries algorithm; it does not duplicate its inference logic.
- Carries the graph hypothesis source-event evidence CIDs into the resulting questions.
- Binds the proposed plan to the graph digest and PER entity version.
- Persists only through PERActiveInquiryMemory.CommitPlan, with a stale-version check. Graph and inquiry memory must share the same PER Entity instance.
- Rejects changed graph snapshots, altered plans, missing evidence, and hypotheses not represented in the graph.

## Deliberate limits

- This increment does not infer facts from arbitrary graph payloads. A trusted graph-to-fact projection must supply the ReasoningFact snapshot; each fact is checked against graph evidence references.
- The existing PlanActiveInquiries logic remains bounded and depends on supplied CompositionHypothesis values. It is not universal natural-language reasoning.
- A graph snapshot digest is recorded in each inquiry rationale; source-event CIDs are preserved in question evidence. The graph remains a projection, while PER inquiry events remain the durable lifecycle authority.
- It does not execute external observations, infer their truth, authenticate assessors, close inquiries automatically, or materialize new PER entities.
- It does not yet update the visual simulator. That is the next integration step after the core contract is validated.

## Verification

The tests cover successful graph-bound planning and PER persistence, evidence/hypothesis binding, stale graph rejection, and plan tampering. Full CI—including all package tests, repeated network tests, and race detection—must pass before this slice is considered validated.
