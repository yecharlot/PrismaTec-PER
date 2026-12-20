# ARKEA Persistent Intellectual Agent Simulator

A deterministic, local experiment that exercises multiple independent PER entities as bounded intellectual agents. Each agent selects its next action from its own committed graph and the explicitly available cross-agent observations; the scheduler only enforces a finite decision budget.

## Run

From the repository root:

```sh
go run ./examples/arkea-agent-simulator
```

Open <http://127.0.0.1:8790>.

By default, the simulator stores its PER/IPFS data in `.arkea-agent-simulator-data`. To choose another location:

```sh
ARKEA_AGENT_SIMULATOR_DATA=/path/to/agent-data go run ./examples/arkea-agent-simulator
```

The dashboard offers:
- **Run scenario** — executes four persistent agents: Scout, Analyst, Synthesizer, and Critic.
- **Close store and recover** — closes the local Pebble/IPFS store, reopens it, and reconstructs every agent with `per.RecoverEntity` in the same simulator process. This tests store reopen and entity reconstruction, not an operating-system process kill.

## What the experiment does

1. Scout persists a synthetic weak-signal observation.
2. Analyst independently persists a synthetic offline-relay observation.
3. Synthesizer imports both observations by verified CID, preserving the source agents as external provenance.
4. Synthesizer verifies the referenced evidence bytes, projects committed graph observations into typed `ReasoningFact` values, and applies a bounded Horn rule to derive a possible network coverage gap.
5. Critic persists explicit counterevidence against that conclusion.
6. Synthesizer imports the counterevidence and reasons again. The contradiction is retained and the conclusion remains Zyrion Indeterminate.
7. PER commits each agent's own graph and state transitions under that agent's own capability grants. The policy loop stops at a bounded fixed point or decision budget.

## Verification targets

The test suite checks:
- independent RootCIDs and separate entity histories;
- content-addressed observation exchange with source provenance;
- graph-to-fact projection;
- recursive symbolic derivation;
- explicit contradictory evidence and Indeterminate preservation;
- no conversion of missing observations into False;
- rejection of cross-agent mutation attempts;
- store close/reopen and entity reconstruction, preserving RootCID, version, history, state, and graph;
- idempotent replay after recovery.

## Deliberate limits

This is a deterministic research simulator, not a general-purpose autonomous AI and not a production multi-node network. It does not use an LLM, perform universal natural-language understanding, learn arbitrary rules, establish real-world truth, elect leaders, or implement distributed consensus. Its observations and counter-observations are synthetic. Each agent has its own PER RootCID and authority boundary; the current experiment uses one local IPFS/Pebble datastore shared by those independent roots. It proves local persistence and reconstruction after reopening the datastore, not a hard OS-process crash test, recovery across machines, or custody transfer between untrusted operators.
