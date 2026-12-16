# ARKEA generic persistent-agent contracts

This phase adds role-independent agent decision contracts and a bounded graph-backed inquiry cycle.

## Separation of concerns

- Goals describe what an agent is trying to achieve and how subgoals relate.
- Policy proposes candidate actions from a bounded snapshot; it does not commit.
- Capabilities describe locally available operations. They do not grant PER authority.
- Observations provide the current evidence context.
- Budget bounds proposal count, action cost and goal hierarchy depth.
- PER remains the only authority for identity, committed state and evolution.

The planner validates goal hierarchies, rejects malformed proposals, filters inactive goals, unavailable capabilities and over-budget actions, then selects by priority, cost and stable ID. It does not execute actions or invent objectives.

CommitPersistentAgentState stores the descriptor and last decision through Entity.RequestTransition. A separate action executor and richer lifecycle protocol are not implied by this first contract.

## Graph-backed inquiry cycle

An active root goal may explicitly reference committed hypothesis IDs. The inquiry cycle:

1. Loads the agent's persistent PER state and the current intellectual graph.
2. Verifies graph observation evidence by reading the CID-addressed bytes and checking observation ID, source, statement, and Zyrion value.
3. Resolves only the hypothesis IDs named by active root goals; a missing or altered graph hypothesis is rejected.
4. Derives bounded inquiry questions from the committed hypothesis and its two-premise paths.
5. Creates deterministic child goals linked to the exact hypothesis and parent goal.
6. Persists child goals through `RequestTransition`, then replans against the new PER version.
7. Commits inquiry questions through the existing PER active-inquiry event stream.

The goal transition precedes the inquiry-plan transition. If the process stops between them, a retry finds the already-persisted child goal and completes the inquiry commit. Repeated successful runs do not duplicate subgoals or pending inquiry events.

The cycle uses separate agent, graph, and inquiry capability grants. It does not execute observations, invent hypotheses, promote Indeterminate to True, or grant external observers authority. A hypothesis reference absent from the committed graph is an error. Empty verified observation sets return `awaiting-evidence`; they are not interpreted as False.

## Persistence and recovery evidence

The integration tests close the IPFS/Pebble store, reopen it, recover the entity through `RecoverEntity`, and verify RootCID, version, transition history, agent subgoals, intellectual graph objects, and active-inquiry records. They also retry the inquiry cycle after recovery and verify that no duplicate subgoals or inquiry records are committed.

This is a store-close/reopen recovery test within one test process. It is stronger than a simple in-memory reconstruction, but it is not yet a test that kills one OS process and starts a separate process to recover the entity. Multi-host recovery, distributed custody transfer, consensus, and atomic cross-stream transactions are not claimed.

The two PER transitions (subgoal state and inquiry plan) are individually atomic and version-fenced, not one cross-stream transaction. The deterministic retry path handles interruption between them; it does not claim atomic multi-stream commit.

## Current limits

- Policy implementations are supplied by the application; there is no universal goal-discovery algorithm.
- No arbitrary language understanding, automatic rule learning, or LLM authority is introduced.
- Capability descriptions are not security credentials; PER authority remains decisive.
- The initial budget is per planning step, not a global compute or wall-clock accounting system.
- Goal state is committed as one PER snapshot value; event-level goal history remains future work.
- No action executor, scheduler, multi-node agent runtime, or open-ended autonomous objective invention is included.
