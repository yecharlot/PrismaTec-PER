# ARKEA Capability Experiments 0.1

## Purpose

This protocol separates demonstrated behavior from architectural hypotheses. It exercises the current ARKEA mechanisms with explicit, reproducible inputs. It does not claim general intelligence, unrestricted natural-language understanding, autonomous rule discovery, or a functioning multi-node cognitive network.

## Reproducible commands

From the repository root:

```sh
go test ./arkea/... -run 'TestARKEACapabilityExperiment' -count=1 -v
go test ./arkea/... -run 'TestReason|TestGenerateCandidate|TestUnifyValidation|TestPERActiveInquiry' -count=1 -v
go test ./arkea/mcp/... -run 'TestClient|TestBuildToolArgumentProposal|TestPERInquiryResearchPlanner|TestPersistToolObservation' -count=1 -v
go test ./...
go test -race ./...
```

The first command is the integrated demonstration added in `arkea/capability_experiment_test.go`. The remaining commands exercise focused unit and lifecycle tests already present in the repository. CI is the authoritative shared execution record; local commands should be run with the repository's declared Go toolchain.

## Experiment 1 — recursive relational inference

Input facts:

- `warehouse-a supplies hub-b`
- `hub-b supplies hub-c`
- `hub-c supplies warehouse-d`

Rule:

```text
supplies(X,Y) AND supplies(Y,Z) -> supplies(X,Z)
```

Expected observable result:

- ARKEA derives `warehouse-a supplies warehouse-d`.
- The derivation records the PER RootCID and observed version.
- The conclusion retains the evidence references from all supporting premises.
- A second case with an Indeterminate premise must yield an Indeterminate conclusion, not True.

What this proves: bounded Horn-style relational closure over explicitly supplied symbolic facts and rules, with ternary uncertainty and provenance.

What it does not prove: discovery of arbitrary rules from raw data, general semantic understanding, or truth of the supplied facts.

## Experiment 2 — three-dimensional validation

The integrated test evaluates a candidate with internal, relational, and external assessments.

Expected observable result:

- Three True assessments produce DecisionAccept within their declared contexts.
- Replacing the external assessment with Indeterminate produces DecisionGatherEvidence and preserves Indeterminate.

What this proves: the three dimensions are mandatory and uncertainty is not converted into acceptance by majority vote.

What it does not prove: that the assessments themselves are objectively correct. Their evidence and assessor quality remain external inputs.

## Experiment 3 — bounded capability composition

The integrated test creates a parent PER entity with two declared source capabilities, records a structural insufficiency, and asks the candidate generator to compose a proposed capability.

Expected observable result:

- The candidate identifies both source capabilities and the parent RootCID/version.
- Eligibility is conditional on the supplied three-dimensional assessments.
- Candidate generation does not mutate the parent PER entity or mint a new PER identity.

What this proves: ARKEA can construct a bounded, provenance-bearing capability candidate from declared components.

What it does not prove: automatic implementation of the capability, autonomous evaluation of its usefulness, or materialization as an independently evolving PER organism.

## Experiment 4 — active inquiry and evidence lifecycle

Existing tests in `arkea/active_inquiry_per_test.go` exercise:

- deterministic inquiry planning from a supported composition hypothesis;
- commitment of the plan through a PER transition;
- receipt of observations tied to the exact inquiry target;
- preservation of Indeterminate observations;
- content-addressed storage of external source payloads;
- recovery of inquiry records and event history from the committed PER head;
- idempotent redelivery of an already committed observation.

What this proves: a bounded inquiry lifecycle can persist and recover through PER without treating receipt as truth or automatic hypothesis revision.

What it does not prove: autonomous scheduling, remote agent dispatch, consensus, or automatic source trust.

## Experiment 5 — MCP cooperation boundary

Existing tests in `arkea/mcp` exercise server negotiation, capability discovery and pagination, exact local grants, bounded schema validation, deterministic research planning, conservative argument proposals, and persistence of supported observations as Indeterminate evidence.

Important limitation: the current proposal path does not yet persist invocation proposals/review decisions, and the direct local `Client.CallTool` API is not yet gated by an approved PER review record. Do not treat proposal generation as safe autonomous execution.

## Interpretation rubric

| Result | Meaning |
|---|---|
| Test passes | The specific contract represented by that test behaved as expected in that run. |
| Test fails | The behavior is not established; investigate before expanding claims. |
| No test exists | Capability is unverified, even if an architectural design describes it. |
| Synthetic fixture passes | The mechanism works on the fixture; real-world validity still needs independent data and evaluation. |

## Next experiments after the integrated test

1. A realistic Smart-WMS scenario with device, warehouse, lot, and movement evidence, using only explicitly modeled relations.
2. Adversarial contradictions: duplicate claims, conflicting observations, missing provenance, stale versions, and schema drift.
3. Recursive abstraction with explicit depth and resource budgets, measuring whether each generated abstraction adds explanatory or predictive value.
4. Two independent PER nodes exchanging signed/content-addressed observations, measuring recovery, conflict handling, and identity custody. This is not yet demonstrated by the current single-process tests.

## Reporting rule

Every public capability claim must cite the exact test, fixture, and CI run that supports it. A green test suite is evidence of software contract conformance, not proof of universal intelligence or superiority over other AI architectures.
