# ARKEA generic persistent-agent contracts

This phase adds role-independent agent decision contracts.

## Separation of concerns

- Goals describe what an agent is trying to achieve and how subgoals relate.
- Policy proposes candidate actions from a bounded snapshot; it does not commit.
- Capabilities describe locally available operations. They do not grant PER authority.
- Observations provide the current evidence context.
- Budget bounds proposal count, action cost and goal hierarchy depth.
- PER remains the only authority for identity, committed state and evolution.

The planner validates goal hierarchies, rejects malformed proposals, filters inactive goals, unavailable capabilities and over-budget actions, then selects by priority, cost and stable ID. It does not execute actions or invent objectives.

CommitPersistentAgentState stores the descriptor and last decision through Entity.RequestTransition. A separate action executor and richer lifecycle protocol are not implied by this first contract.

## Current limits

- Policy implementations are supplied by the application; there is no universal goal-discovery algorithm.
- No arbitrary language understanding, automatic rule learning, or LLM authority is introduced.
- Capability descriptions are not security credentials; PER authority remains decisive.
- The initial budget is per planning step, not a global compute or wall-clock accounting system.
- Goal state is committed as one PER snapshot value; event-level goal history and hard process-restart integration tests remain next.
