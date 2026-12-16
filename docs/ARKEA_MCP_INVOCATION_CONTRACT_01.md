# ARKEA MCP Invocation Contract 0.1

## Status

Design contract for the next implementation phase. This document does not claim that argument synthesis, review, invocation records, or invocation execution are implemented.

Base: `research/arkea-graph-semantic-model` at `3ae82935e1153c51094e19aef77b01c0c99c90c3`.

## Objective

Extend the existing inquiry-to-tool planning path into a safe, auditable invocation proposal without allowing an MCP server, tool description, language model, or caller to acquire PER authority.

The pipeline must remain explicitly staged:

1. Resolve a committed, pending PER inquiry.
2. Select a discovered MCP capability using the existing deterministic planner and exact local grant.
3. Propose arguments only where a declared schema field has an unambiguous, typed source in the inquiry or explicitly attached trusted local context.
4. Validate the complete argument object against the discovered input schema.
5. Produce a reviewable invocation proposal.
6. Require an explicit local approval decision before calling `Client.CallTool`.
7. Persist the returned observation as untrusted, Indeterminate source evidence through the existing PER path.
8. Evaluate evidence and revise the inquiry only through the existing independent lifecycle.

No stage may silently perform the next stage.

## Non-negotiable invariants

- A tool description is routing metadata, never evidence or authority.
- A schema declares an input contract, never permission to invent missing values.
- Only a local exact `ToolGrant{ServerID, ToolName}` authorizes invocation.
- A matching grant is necessary but not sufficient: invocation still requires review approval.
- The inquiry's persisted target and rationale are read-only inputs to argument proposal.
- No values may be fabricated from lexical similarity, model confidence, defaults, or guessed identifiers.
- Missing, conflicting, or weakly mapped values remain unresolved.
- `null`, empty strings, zero, and empty arrays are not interchangeable with missing values; preserve the distinction required by the schema.
- The full discovered schema is retained and fingerprinted. A changed schema invalidates a prior proposal.
- Approval is bound to the exact proposal digest, server ID, tool name, schema digest, grant snapshot, and inquiry identity/version.
- Any change to those inputs requires a new proposal and a new approval.
- The MCP result remains untrusted. It cannot authenticate its own source, establish truth, or commit a hypothesis revision.
- External MCP callers cannot approve invocations, change grants, or request PER transitions.

## Argument proposal model

Each proposed argument must carry provenance:

- JSON property name and declared JSON type.
- Proposed JSON value, if one is safely derivable.
- Source kind: inquiry target, inquiry rationale, or explicitly supplied local context.
- Source path/reference and normalized source value.
- Mapping rule identifier and version.
- Mapping status: `exact`, `ambiguous`, `missing`, `type-incompatible`, or `unsupported`.

The digest-bound proposal object must preserve unresolved fields instead of dropping them. A required field without a safe value blocks readiness. An optional field without a safe value is omitted; it is not guessed.

### Conservative mapping policy

The first implementation should support only direct, explainable mappings:

- Exact canonical names from the initial mapping registry only: `target_subject`, `target_predicate`, and `target_object` map to those exact fields of the persisted inquiry target; `inquiry_id`, `inquiry_rationale`, and `inquiry_mode` map to their corresponding inquiry fields. Tool descriptions are not used to establish a mapping.
- Explicitly supplied local context is a future extension; it is not implemented in this slice.
- Enumerated values only when the source value exactly matches an allowed enum member.

It must not infer a device ID from a device name, a warehouse code from a place name, a date range from a vague temporal phrase, or any other domain-specific transformation without a separately versioned and tested mapping capability.

No free-form LLM output is accepted as an argument source in this phase.

## Full schema validation

The client validates the serialized argument object against a bounded JSON Schema subset before any tool call.

Initial supported subset:

- `type`: object, string, number, integer, boolean, array, null.
- `properties`, `required`, `additionalProperties`.
- `items` for arrays.
- `enum`.
- Numeric `minimum` / `maximum`.
- String `minLength` / `maxLength`.

Unsupported keywords or ambiguous schema constructs must fail closed with `schema-unsupported`; they must not be silently ignored. Define hard limits for schema bytes, nesting depth, object properties, array items, and string length. Reject duplicate JSON object keys if the decoder/validator can detect them; otherwise document the limitation and use a strict parser before invocation.

The validator must check the final serialized argument object, not merely the proposed source values.

### Validator implementation status

The current branch implements a fail-closed validator for the subset above in `arkea/mcp/schema_validation.go`, and routes the existing `Client.CallTool` argument gate through it. It rejects unsupported keywords, schema-valued `additionalProperties`, malformed/trailing JSON, duplicate object keys, excessive payloads/depth/property counts/array sizes/string sizes, and nested type/required/enum/range/length violations.

Current hard limits: 64 KiB schema, 128 KiB argument payload, nesting depth 16 for schema/value validation (the duplicate-key scanner allows two framing levels), 128 object members, 1,024 array items, and 64 KiB per string or object key. This is a deliberately bounded subset, not a claim of full JSON Schema compliance. The validator does not persist review records or authorize invocation.

### Argument proposal implementation status

The branch now implements an in-memory proposal builder in `arkea/mcp/argument_proposal.go`:

- `PERInquiryResearchPlanner.ProposeArguments(questionID)` resolves the question from committed pending PER inquiry records. It requires the committed inquiry plan ID and opening event CID; caller-supplied inquiry content is not accepted.
- the internal `Client.buildToolArgumentProposal` helper rechecks the current deterministic research plan, exact local grant, and currently discovered tool schema before building the proposal.
- The first mapping registry is intentionally narrow and versioned: `inquiry_id`, `target_subject`, `target_predicate`, `target_object`, `inquiry_rationale`, and `inquiry_mode`. Each copies a string from one exact `InquiryQuestion` field. Generic names such as `device_id`, `warehouse_id`, or `query` are never populated by guessing.
- Tool descriptions and free-form model output are not mapping sources. No local context mapping, identifier resolution, normalization, or domain-specific transformation is implemented.
- Every declared property receives a provenance/status record. Unmapped optional properties remain omitted and marked missing; unmapped required properties block readiness. Type, enum, and string constraints are checked before readiness.
- The proposal binds the committed inquiry event reference, inquiry plan ID, research plan ID, exact server/tool, server metadata, exact schema bytes/digest, serialized argument bytes/digest, and local grant snapshot digest. `ValidateToolArgumentProposal` verifies content integrity.
- The MCP tool `arkea.propose_mcp_arguments` exposes this proposal operation through trusted local wiring. It accepts only `question_id`; it does not accept caller-supplied fields, schemas, grants, or argument values.

This is proposal generation only. Proposals are not yet persisted through PER, review decisions are not implemented, and `Client.CallTool` has not yet been changed to require an approved proposal. A local caller with an existing grant can still call the client API directly; the approval gate is a separate required phase.

## Invocation state machine

Allowed proposal decisions:

- `invocation-ready`: all required fields are safely populated, the schema is supported and valid, and a local grant exists. Still requires review.
- `missing-required-arguments`: one or more required properties have no safe value.
- `ambiguous-arguments`: at least one candidate value has multiple plausible source mappings.
- `type-incompatible`: a candidate value cannot satisfy the declared type or constraints.
- `schema-unsupported`: the schema contains unsupported or invalid constructs.
- `permission-required`: no exact local grant exists.
- `plan-stale`: inquiry, selected capability, schema digest, or grant snapshot differs from the original plan.

Review status is separate from proposal decision:

- `pending`
- `approved`
- `rejected`
- `revoked`

Only `invocation-ready` plus `approved` may proceed to invocation. Review must approve the exact immutable proposal digest, not a mutable draft.

## Immutable ResearchInvocation proposal

The future persisted/auditable proposal should include:

- Invocation proposal ID and deterministic content digest.
- Inquiry ID, target, PER RootCID/version or equivalent committed inquiry event reference.
- Research plan ID.
- Configured server ID and declared server name/version.
- Tool name.
- Exact input schema bytes and schema digest.
- Exact argument bytes and argument digest.
- Per-argument provenance and unresolved fields.
- Local grant snapshot identifying the exact server/tool pair.
- Proposal decision and reason.
- Review status, reviewer identity, timestamp, and approved digest when approved.
- Creation timestamp and format version.

A proposal is not an execution record. Execution must create a separate immutable result record with the exact proposal reference, invocation ID, start/end outcome, transport error or normalized tool result digest, and evidence CID where persistence succeeds.

## Persistence and failure semantics

- Proposals and review decisions must be committed through PER's existing legitimate transition mechanism; no direct manifest edits or side-channel writes.
- Approval must be a distinct transition from proposal creation.
- Invocation outcome must be recorded separately from approval.
- If the remote call succeeds but PER persistence fails, the response/evidence block may be orphaned, but it is not part of recoverable committed state. The system must report this explicitly and must not pretend the observation was accepted.
- Retries must preserve invocation identity and distinguish a retry of the same request from a new invocation.
- No automatic retry of non-idempotent tools in this phase.
- A timeout is an unknown outcome, not proof that the remote operation did not happen.

## Required tests (three verification cycles)

### Cycle 1 — deterministic unit tests

- Exact safe mapping from explicitly typed inquiry/context values.
- Missing required argument blocks readiness.
- Ambiguous source mappings block readiness.
- Type, enum, length, numeric, array-item, and nested-object constraints.
- Unsupported schema keyword fails closed.
- Schema digest changes invalidate the proposal.
- Grant absent/revoked invalidates readiness.
- Unknown fields rejected when `additionalProperties=false`.
- No LLM-generated or lexical-guess values enter the argument object.

### Cycle 2 — lifecycle and persistence tests

- Proposal creation does not invoke a tool.
- Pending review cannot invoke.
- Approval of a different digest cannot invoke.
- Revocation blocks invocation.
- Inquiry version/RootCID change invalidates proposal and approval.
- Proposal, approval, execution outcome, and observation are distinct committed events.
- Failed PER commit does not appear in replay/recovery.
- Duplicate proposal/approval delivery is idempotent; same identity with changed content conflicts.

### Cycle 3 — adversarial and race tests

- Malicious descriptions and schema text cannot override local policy.
- Additional properties, oversized payloads, deeply nested schemas, malformed JSON, and duplicate keys are rejected.
- Grant changes concurrent with approval/invocation are fenced by a stable grant snapshot or rechecked under a serialized critical section.
- Concurrent approvals/revocations cannot produce two conflicting terminal decisions.
- Timeout and transport disconnect are represented as unknown outcomes.
- Race detector covers proposal, review, grant lookup, and invocation boundaries.

## Explicit non-goals

This phase does not implement autonomous tool execution, automatic approval, arbitrary natural-language-to-API argument conversion, remote MCP authentication, generalized JSON Schema support, distributed consensus, automatic retries, or trust in external tool results.

## Completion criterion

The phase is complete only when an independently recoverable PER record can prove what ARKEA proposed, which exact local permission was present, what exact bytes were approved, who/what approved them, whether the invocation was attempted, and what untrusted result was received—without granting the remote server any authority over PER identity or evolution.
