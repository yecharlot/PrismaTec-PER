package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/yecharlot/PrismaTec-PER/arkea"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const (
	agentCapability = "agent:act"
	scenarioKey     = "agent-simulator.scenario.complete"
)

type authenticator struct{}

func (authenticator) Authenticate(context.Context, string) error { return nil }

type stateOperation struct{ values map[string]string }

func (o stateOperation) Apply(state *per.MutableState) error {
	for key, value := range o.values {
		state.Set(key, value)
	}
	return nil
}

type agent struct {
	id     string
	role   string
	entity *per.Entity
	graph  *arkea.PERIntellectualGraph
	store  *per.IPFSStore
}

type world struct {
	path   string
	store  *per.IPFSStore
	agents map[string]*agent
}

type agentView struct {
	ID            string `json:"id"`
	Role          string `json:"role"`
	RootCID       string `json:"root_cid"`
	NodeID        string `json:"node_id"`
	PeerID        string `json:"peer_id"`
	Version       uint64 `json:"version"`
	Status        string `json:"status"`
	LastAction    string `json:"last_action"`
	GraphObjects  int    `json:"graph_objects"`
	HistoryLength int    `json:"history_length"`
}

type simulationReport struct {
	Scenario       string                 `json:"scenario"`
	Agents         []agentView            `json:"agents"`
	Derived        []arkea.ReasoningFact  `json:"derived"`
	Contradictions []arkea.Statement     `json:"contradictions"`
	Validation     validationView         `json:"validation"`
	Events         []string                `json:"events"`
	Recovered      bool                    `json:"recovered"`
	Complete       bool                    `json:"complete"`
}

type validationView struct {
	Value       string `json:"value"`
	Decision    string `json:"decision"`
	Explanation string `json:"explanation"`
}

func newWorld(path string) (*world, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("agent simulator: data path is required")
	}
	if err := os.MkdirAll(filepath.Clean(path), 0o700); err != nil {
		return nil, err
	}
	store, err := per.OpenIPFSStore(path)
	if err != nil {
		return nil, err
	}
	w := &world{path: path, store: store, agents: make(map[string]*agent)}
	roles := []struct{ id, role string }{
		{"scout", "field observer"},
		{"analyst", "relational analyst"},
		{"synthesizer", "hypothesis synthesizer"},
		{"critic", "independent challenger"},
	}
	for _, item := range roles {
		a, err := w.openAgent(item.id, item.role)
		if err != nil {
			_ = store.Close()
			return nil, err
		}
		w.agents[item.id] = a
	}
	return w, nil
}

func (w *world) openAgent(id, role string) (*agent, error) {
	root := per.RootCID("arkea-agent:" + id)
	actor := "agent:" + id
	config := per.Config{
		Identity: per.Identity{
			RootCID: root,
			NodeID:  per.NodeID("node:" + id + ":local"),
			PeerID:  per.PeerID("peer:" + id + ":local"),
		},
		Authority: per.NewAuthority("owner:"+id, map[string][]string{actor: {agentCapability}}),
		Initial: map[string]string{
			"agent.id": id, "agent.role": role, "agent.status": "ready", "agent.last_action": "created",
		},
		Authenticator: authenticator{}, Persister: w.store, Outbox: w.store,
	}
	entity, err := per.RecoverEntity(context.Background(), config)
	if err != nil {
		return nil, fmt.Errorf("recover agent %s: %w", id, err)
	}
	graph, err := arkea.NewPERIntellectualGraph(entity, w.store, actor, agentCapability)
	if err != nil {
		return nil, err
	}
	return &agent{id: id, role: role, entity: entity, graph: graph, store: w.store}, nil
}

func (w *world) close() error {
	if w == nil || w.store == nil {
		return nil
	}
	return w.store.Close()
}

func (a *agent) commitStatus(ctx context.Context, action, status string) error {
	snapshot := a.entity.Snapshot()
	_, err := a.entity.RequestTransition(ctx, per.TransitionRequest{
		ID:      fmt.Sprintf("agent:%s:status:%d", a.id, snapshot.Version+1),
		ActorID: "agent:" + a.id, Capability: agentCapability, ExpectedVersion: snapshot.Version,
		Operation: stateOperation{values: map[string]string{
			"agent.status": status, "agent.last_action": action,
		}},
	})
	return err
}

func (a *agent) publishObservation(ctx context.Context, id string, statement arkea.Statement, value per.ZyrionValue, description string, now time.Time) (string, error) {
	content, err := json.Marshal(arkea.GraphReasoningEvidence{
		ObservationID: id, SourceID: a.id, Statement: statement, Value: value, Description: description,
	})
	if err != nil {
		return "", err
	}
	cid, err := a.store.PutBlock(ctx, content)
	if err != nil {
		return "", err
	}
	evidencePayload, _ := json.Marshal(arkea.GraphEvidenceReference{ObservationID: id, SourceID: a.id, ContentCID: cid})
	evidence, err := arkea.NewGraphObject(a.entity.Identity().RootCID, "evidence:"+id, arkea.GraphObjectEvidence, 1, evidencePayload, nil, []string{cid})
	if err != nil {
		return "", err
	}
	observationPayload, _ := json.Marshal(arkea.GraphReasoningObservation{
		ObservationID: id, Statement: statement, Value: value, SourceID: a.id,
	})
	observation, err := arkea.NewGraphObject(a.entity.Identity().RootCID, "observation:"+id, arkea.GraphObjectObservation, 1, observationPayload, nil, []string{cid})
	if err != nil {
		return "", err
	}
	_, err = a.graph.Commit(ctx, arkea.GraphDelta{Objects: []arkea.GraphObject{evidence, observation}}, a.entity.Snapshot().Version, now)
	if err != nil {
		return "", err
	}
	if err := a.commitStatus(ctx, "published observation "+id, "active"); err != nil {
		return "", err
	}
	return cid, nil
}

// receiveObservation copies a verified CID-backed observation into the receiving
// agent's graph. The source identity remains external provenance; it never becomes
// authority over the receiving entity.
func (a *agent) receiveObservation(ctx context.Context, source *agent, observationID string, now time.Time) error {
	if source == nil || source == a {
		return fmt.Errorf("agent simulator: invalid observation source")
	}
	sourceGraph, err := source.graph.Load(ctx)
	if err != nil {
		return err
	}
	if _, err := arkea.ReasoningFactsFromGraphWithEvidence(ctx, sourceGraph, a.store); err != nil {
		return fmt.Errorf("agent simulator: source observation evidence is not valid: %w", err)
	}
	sourceID := "observation:" + observationID
	var sourceObject *arkea.GraphObject
	for i := range sourceGraph.Objects {
		object := &sourceGraph.Objects[i]
		if object.ID == sourceID && object.Kind == arkea.GraphObjectObservation && (sourceObject == nil || object.Version > sourceObject.Version) {
			sourceObject = object
		}
	}
	if sourceObject == nil || len(sourceObject.EvidenceCIDs) == 0 {
		return fmt.Errorf("agent simulator: source observation is not committed")
	}
	for _, cid := range sourceObject.EvidenceCIDs {
		if _, err := a.store.GetBlock(ctx, cid); err != nil {
			return fmt.Errorf("agent simulator: source evidence failed CID verification: %w", err)
		}
	}
	root := a.entity.Identity().RootCID
	var sourceObservation arkea.GraphReasoningObservation
	if err := json.Unmarshal(sourceObject.Payload, &sourceObservation); err != nil {
		return err
	}
	var evidenceObjects []arkea.GraphObject
	for index, cid := range sourceObject.EvidenceCIDs {
		evidencePayload, _ := json.Marshal(arkea.GraphEvidenceReference{
			ObservationID: sourceObservation.ObservationID, SourceID: sourceObservation.SourceID,
			ContentCID: cid,
		})
		evidenceObject, err := arkea.NewGraphObject(root,
			fmt.Sprintf("received-evidence:%s:%s:%d", source.id, observationID, index),
			arkea.GraphObjectEvidence, 1, evidencePayload, []arkea.GraphObjectRef{{
				RootCID: source.entity.Identity().RootCID, ObjectID: sourceObject.ID, Version: sourceObject.Version, External: true,
			}}, []string{cid})
		if err != nil {
			return err
		}
		evidenceObjects = append(evidenceObjects, evidenceObject)
	}

	observation, err := arkea.NewGraphObject(root, "received-observation:"+source.id+":"+observationID, arkea.GraphObjectObservation, 1, sourceObject.Payload, []arkea.GraphObjectRef{{
		RootCID: source.entity.Identity().RootCID, ObjectID: sourceObject.ID, Version: sourceObject.Version, External: true,
	}}, sourceObject.EvidenceCIDs)
	if err != nil {
		return err
	}
	_, err = a.graph.Commit(ctx, arkea.GraphDelta{Objects: append(evidenceObjects, observation)}, a.entity.Snapshot().Version, now)
	if err != nil {
		return err
	}
	return a.commitStatus(ctx, "received observation from "+source.id, "active")
}

func (a *agent) reason(ctx context.Context, now time.Time) (arkea.ReasoningResult, error) {
	graph, err := a.graph.Load(ctx)
	if err != nil {
		return arkea.ReasoningResult{}, err
	}
	facts, err := arkea.ReasoningFactsFromGraphWithEvidence(ctx, graph, a.store)
	if err != nil {
		return arkea.ReasoningResult{}, err
	}
	rule := arkea.InferenceRule{
		ID: "coverage-gap-from-weak-signal-and-offline-relay",
		Premises: []arkea.Pattern{
			{Subject: "network", Predicate: "signal", Object: "weak"},
			{Subject: "relay", Predicate: "status", Object: "offline"},
		},
		Conclusion: arkea.Pattern{Subject: "network", Predicate: "coverage", Object: "gap"},
	}
	result, err := arkea.Reason(ctx, arkea.ReasoningRequest{
		RootCID: a.entity.Identity().RootCID, ObservedVersion: a.entity.Snapshot().Version,
		Facts: facts, Rules: []arkea.InferenceRule{rule},
		Options: arkea.ReasoningOptions{MaxRounds: 8, MaxDerivations: 128, MaxEvaluations: 2048},
	})
	if err != nil {
		return arkea.ReasoningResult{}, err
	}
	if len(result.Derivations) > 0 {
		payload, err := json.Marshal(result)
		if err != nil {
			return arkea.ReasoningResult{}, err
		}
		evidence := append([]string(nil), result.Derivations[0].Conclusion.EvidenceCIDs...)
		var provenance []arkea.GraphObjectRef
		for _, object := range graph.Objects {
			if object.Kind == arkea.GraphObjectObservation {
				provenance = append(provenance, arkea.GraphObjectRef{RootCID: object.RootCID, ObjectID: object.ID, Version: object.Version})
			}
		}
		latest := uint64(0)
		for _, object := range graph.Objects {
			if object.ID == "derivation:coverage-gap" && object.Version > latest {
				latest = object.Version
			}
		}
		derived, err := arkea.NewGraphObject(graph.RootCID, "derivation:coverage-gap", arkea.GraphObjectDerivation, latest+1, payload, provenance, evidence)
		if err != nil {
			return arkea.ReasoningResult{}, err
		}
		if _, err := a.graph.Commit(ctx, arkea.GraphDelta{Objects: []arkea.GraphObject{derived}}, a.entity.Snapshot().Version, now); err != nil {
			return arkea.ReasoningResult{}, err
		}
	}
	status := "awaiting-evidence"
	if len(result.Contradictions) > 0 {
		status = "conflicted"
	} else if len(result.Derivations) > 0 {
		status = "reasoned-awaiting-validation"
	}
	if err := a.commitStatus(ctx, "completed bounded reasoning", status); err != nil {
		return arkea.ReasoningResult{}, err
	}
	return result, nil
}


type agentAction struct {
	kind          string
	sourceID      string
	observationID string
}

func latestObject(graph arkea.IntellectualGraph, id string, kind arkea.GraphObjectKind) (arkea.GraphObject, bool) {
	var latest arkea.GraphObject
	found := false
	for _, object := range graph.Objects {
		if object.ID == id && object.Kind == kind && (!found || object.Version > latest.Version) {
			latest, found = object, true
		}
	}
	return latest, found
}

// chooseAction is a bounded local policy: each agent selects its next action
// from its committed graph and the explicitly shared observations available
// from other agents. The scheduler does not prescribe the action sequence.
func (a *agent) chooseAction(ctx context.Context, w *world) (agentAction, error) {
	graph, err := a.graph.Load(ctx)
	if err != nil {
		return agentAction{}, err
	}
	switch a.id {
	case "scout":
		if _, ok := latestObject(graph, "observation:signal-weak", arkea.GraphObjectObservation); !ok {
			return agentAction{kind: "observe-signal"}, nil
		}
	case "analyst":
		if _, ok := latestObject(graph, "observation:relay-offline", arkea.GraphObjectObservation); !ok {
			return agentAction{kind: "observe-relay"}, nil
		}
	case "critic":
		synthesizer := w.agents["synthesizer"]
		synthGraph, err := synthesizer.graph.Load(ctx)
		if err != nil {
			return agentAction{}, err
		}
		if _, hasDerivation := latestObject(synthGraph, "derivation:coverage-gap", arkea.GraphObjectDerivation); hasDerivation {
			if _, hasCounter := latestObject(graph, "observation:coverage-counterexample", arkea.GraphObjectObservation); !hasCounter {
				return agentAction{kind: "challenge"}, nil
			}
		}
	case "synthesizer":
		scout := w.agents["scout"]
		scoutGraph, err := scout.graph.Load(ctx)
		if err != nil {
			return agentAction{}, err
		}
		if _, available := latestObject(scoutGraph, "observation:signal-weak", arkea.GraphObjectObservation); available {
			if _, imported := latestObject(graph, "received-observation:scout:signal-weak", arkea.GraphObjectObservation); !imported {
				return agentAction{kind: "receive", sourceID: "scout", observationID: "signal-weak"}, nil
			}
		}
		analyst := w.agents["analyst"]
		analystGraph, err := analyst.graph.Load(ctx)
		if err != nil {
			return agentAction{}, err
		}
		if _, available := latestObject(analystGraph, "observation:relay-offline", arkea.GraphObjectObservation); available {
			if _, imported := latestObject(graph, "received-observation:analyst:relay-offline", arkea.GraphObjectObservation); !imported {
				return agentAction{kind: "receive", sourceID: "analyst", observationID: "relay-offline"}, nil
			}
		}
		critic := w.agents["critic"]
		criticGraph, err := critic.graph.Load(ctx)
		if err != nil {
			return agentAction{}, err
		}
		if _, available := latestObject(criticGraph, "observation:coverage-counterexample", arkea.GraphObjectObservation); available {
			if _, imported := latestObject(graph, "received-observation:critic:coverage-counterexample", arkea.GraphObjectObservation); !imported {
				return agentAction{kind: "receive", sourceID: "critic", observationID: "coverage-counterexample"}, nil
			}
			derivation, exists := latestObject(graph, "derivation:coverage-gap", arkea.GraphObjectDerivation)
			if exists && derivation.Version < 2 {
				return agentAction{kind: "reason"}, nil
			}
		}
		if _, exists := latestObject(graph, "derivation:coverage-gap", arkea.GraphObjectDerivation); !exists {
			_, hasScout := latestObject(graph, "received-observation:scout:signal-weak", arkea.GraphObjectObservation)
			_, hasAnalyst := latestObject(graph, "received-observation:analyst:relay-offline", arkea.GraphObjectObservation)
			if hasScout && hasAnalyst {
				return agentAction{kind: "reason"}, nil
			}
		}
	}
	return agentAction{kind: "wait"}, nil
}

func (w *world) runScenario(ctx context.Context) (simulationReport, error) {
	planner := w.agents["synthesizer"]
	if planner == nil {
		return simulationReport{}, fmt.Errorf("agent simulator: synthesizer unavailable")
	}
	if planner.entity.Snapshot().Data()[scenarioKey] == "true" {
		return w.report(ctx, nil, nil, false), nil
	}
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	order := []string{"scout", "analyst", "synthesizer", "critic"}
	var events []string
	var final arkea.ReasoningResult
	for tick := 0; tick < 16; tick++ {
		didWork := false
		for _, id := range order {
			current := w.agents[id]
			action, err := current.chooseAction(ctx, w)
			if err != nil {
				return simulationReport{}, err
			}
			if action.kind == "wait" {
				continue
			}
			didWork = true
			at := now.Add(time.Duration(tick*4+len(events)) * time.Second)
			switch action.kind {
			case "observe-signal":
				_, err = current.publishObservation(ctx, "signal-weak", arkea.Statement{Subject: "network", Predicate: "signal", Object: "weak"}, per.ZyrionTrue, "Synthetic field sensor reports weak signal.", at)
				events = append(events, "Scout selected and persisted a weak-signal observation.")
			case "observe-relay":
				_, err = current.publishObservation(ctx, "relay-offline", arkea.Statement{Subject: "relay", Predicate: "status", Object: "offline"}, per.ZyrionTrue, "Synthetic relay monitor reports offline state.", at)
				events = append(events, "Analyst selected and persisted an offline-relay observation.")
			case "receive":
				err = current.receiveObservation(ctx, w.agents[action.sourceID], action.observationID, at)
				events = append(events, current.id+" selected an available external observation from "+action.sourceID+".")
			case "challenge":
				_, err = current.publishObservation(ctx, "coverage-counterexample", arkea.Statement{Subject: "network", Predicate: "coverage", Object: "gap"}, per.ZyrionFalse, "Synthetic independent probe disputes the inferred coverage gap.", at)
				events = append(events, "Critic selected a counterexample after inspecting the committed derivation.")
			case "reason":
				final, err = current.reason(ctx, at)
				events = append(events, "Synthesizer selected bounded reasoning from its current graph snapshot.")
			default:
				err = fmt.Errorf("agent simulator: unknown policy action %q", action.kind)
			}
			if err != nil {
				return simulationReport{}, err
			}
		}
		graph, err := planner.graph.Load(ctx)
		if err != nil {
			return simulationReport{}, err
		}
		derivation, hasSecondDerivation := latestObject(graph, "derivation:coverage-gap", arkea.GraphObjectDerivation)
		_, hasCounter := latestObject(graph, "received-observation:critic:coverage-counterexample", arkea.GraphObjectObservation)
		if hasSecondDerivation && derivation.Version >= 2 && hasCounter {
			break
		}
		if !didWork {
			return simulationReport{}, fmt.Errorf("agent simulator: bounded policy reached a fixed point before completing the investigation")
		}
		if tick == 15 {
			return simulationReport{}, fmt.Errorf("agent simulator: decision budget exhausted")
		}
	}
	if len(final.Contradictions) == 0 {
		return simulationReport{}, fmt.Errorf("agent simulator: critic counterevidence was not incorporated into final reasoning")
	}
	assessments := []arkea.DimensionAssessment{
		{Dimension: arkea.DimensionInternal, Value: per.ZyrionTrue, Context: "agent graph and evidence contract", Rationale: "all projected observations carry verified content references", EvidenceCIDs: []string{"sim:internal-contract"}},
		{Dimension: arkea.DimensionRelational, Value: per.ZyrionTrue, Context: "bounded symbolic inference", Rationale: "the two committed premises satisfy the declared rule", EvidenceCIDs: []string{"sim:relational-rule"}},
		{Dimension: arkea.DimensionExternal, Value: per.ZyrionIndeterminate, Context: "independent field validation", Rationale: "the scenario is synthetic and contradictory observations require further investigation", EvidenceCIDs: []string{"sim:external-pending"}},
	}
	validation, err := arkea.UnifyValidation(assessments)
	if err != nil {
		return simulationReport{}, err
	}
	snapshot := planner.entity.Snapshot()
	_, err = planner.entity.RequestTransition(ctx, per.TransitionRequest{
		ID:      fmt.Sprintf("agent:synthesizer:scenario-complete:%d", snapshot.Version+1),
		ActorID: "agent:synthesizer", Capability: agentCapability, ExpectedVersion: snapshot.Version,
		Operation: stateOperation{values: map[string]string{scenarioKey: "true", "agent.status": "awaiting-independent-evidence"}},
	})
	if err != nil {
		return simulationReport{}, err
	}
	target := arkea.Statement{Subject: "network", Predicate: "coverage", Object: "gap"}
	derived := summarizeStatement(final.Facts, target)
	report := w.report(ctx, derived, final.Contradictions, false)
	report.Scenario = "persistent-agent-network-investigation"
	report.Events = events
	report.Validation = validationView{Value: validation.Value.String(), Decision: decisionName(validation.Decision), Explanation: validation.Explanation}
	report.Complete = true
	return report, nil
}

func (w *world) report(ctx context.Context, derived []arkea.ReasoningFact, contradictions []arkea.Statement, recovered bool) simulationReport {
	report := simulationReport{Scenario: "persistent-agent-network-investigation", Derived: derived, Contradictions: contradictions, Recovered: recovered}
	ids := make([]string, 0, len(w.agents))
	for id := range w.agents {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		a := w.agents[id]
		graph, _ := a.graph.Load(ctx)
		data := a.entity.Snapshot().Data()
		report.Agents = append(report.Agents, agentView{
			ID: id, Role: a.role, RootCID: string(a.entity.Identity().RootCID),
			NodeID: string(a.entity.Identity().NodeID), PeerID: string(a.entity.Identity().PeerID),
			Version: a.entity.Snapshot().Version, Status: data["agent.status"], LastAction: data["agent.last_action"],
			GraphObjects: len(graph.Objects), HistoryLength: len(a.entity.History()),
		})
		if id == "synthesizer" && data[scenarioKey] == "true" {
			report.Complete = true
		}
	}
	return report
}

func (w *world) restart() (*world, error) {
	if err := w.close(); err != nil {
		return nil, err
	}
	next, err := newWorld(w.path)
	if err != nil {
		return nil, err
	}
	return next, nil
}

func decisionName(decision arkea.ValidationDecision) string {
	switch decision {
	case arkea.DecisionAccept:
		return "ACCEPT"
	case arkea.DecisionGatherEvidence:
		return "GATHER_EVIDENCE"
	case arkea.DecisionCorrect:
		return "CORRECT"
	case arkea.DecisionReorganize:
		return "REORGANIZE"
	case arkea.DecisionGenerateAbstraction:
		return "GENERATE_ABSTRACTION"
	default:
		return "UNKNOWN"
	}
}

func summarizeStatement(facts []arkea.ReasoningFact, target arkea.Statement) []arkea.ReasoningFact {
	hasTrue, hasFalse, hasIndeterminate := false, false, false
	var evidence []string
	for _, fact := range facts {
		if fact.Statement != target {
			continue
		}
		evidence = append(evidence, fact.EvidenceCIDs...)
		switch fact.Value {
		case per.ZyrionTrue:
			hasTrue = true
		case per.ZyrionFalse:
			hasFalse = true
		case per.ZyrionIndeterminate:
			hasIndeterminate = true
		}
	}
	if !hasTrue && !hasFalse && !hasIndeterminate {
		return nil
	}
	value := per.ZyrionFalse
	switch {
	case hasTrue && (hasFalse || hasIndeterminate):
		value = per.ZyrionIndeterminate
	case hasTrue:
		value = per.ZyrionTrue
	case hasIndeterminate:
		value = per.ZyrionIndeterminate
	}
	sort.Strings(evidence)
	unique := evidence[:0]
	for _, cid := range evidence {
		if len(unique) == 0 || unique[len(unique)-1] != cid {
			unique = append(unique, cid)
		}
	}
	return []arkea.ReasoningFact{{Statement: target, Value: value, EvidenceCIDs: unique}}
}
