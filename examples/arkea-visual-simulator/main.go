package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/yecharlot/PrismaTec-PER/arkea"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

//go:embed web/index.html
var web embed.FS

type authenticator struct{}

func (authenticator) Authenticate(context.Context, string) error { return nil }

type memoryStore struct {
	mu       sync.Mutex
	records  []per.Record
	messages []per.OutboxMessage
}

func (s *memoryStore) PersistWithOutbox(_ context.Context, record per.Record, message per.OutboxMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = append(s.records, record)
	s.messages = append(s.messages, message)
	return nil
}
func (s *memoryStore) LoadRecords(_ context.Context, root per.RootCID) ([]per.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []per.Record
	for _, record := range s.records {
		if record.Identity.RootCID == root {
			out = append(out, record)
		}
	}
	return out, nil
}
func (s *memoryStore) Claim(_ context.Context, worker string, limit int, lease time.Duration) ([]per.OutboxMessage, error) {
	return nil, nil
}
func (s *memoryStore) Ack(context.Context, string, string) error { return nil }
func (s *memoryStore) Retry(context.Context, string, string, time.Time, string) error { return nil }

type setOperation struct{ key, value string }

func (o setOperation) Apply(state *per.MutableState) error {
	state.Set(o.key, o.value)
	return nil
}

type simulator struct {
	mu     sync.Mutex
	entity *per.Entity
	store  *memoryStore
}

type response struct {
	RootCID         string            `json:"root_cid"`
	NodeID          string            `json:"node_id"`
	Version         uint64            `json:"version"`
	PreviousVersion uint64            `json:"previous_version"`
	TransitionHash  string            `json:"transition_hash"`
	Facts           []factView        `json:"facts"`
	Derivations     []derivationView  `json:"derivations"`
	Contradictions  []arkea.Statement `json:"contradictions"`
	Rounds          int               `json:"rounds"`
	Evaluations     int               `json:"evaluations"`
	Truncated       bool              `json:"truncated"`
	Validation      validationView    `json:"validation"`
	History         []historyView     `json:"history"`
	Mode            string            `json:"mode"`
}
type factView struct {
	Statement arkea.Statement `json:"statement"`
	Value     string          `json:"value"`
	Evidence  []string        `json:"evidence"`
	Derived   bool            `json:"derived"`
}
type derivationView struct {
	Rule       string            `json:"rule"`
	Conclusion arkea.Statement   `json:"conclusion"`
	Value      string            `json:"value"`
	Premises   []arkea.Statement `json:"premises"`
	Evidence   []string          `json:"evidence"`
}
type validationView struct {
	Value       string          `json:"value"`
	Decision    string          `json:"decision"`
	Explanation string          `json:"explanation"`
	Dimensions  []dimensionView `json:"dimensions"`
}
type dimensionView struct {
	Name     string   `json:"name"`
	Value    string   `json:"value"`
	Context  string   `json:"context"`
	Evidence []string `json:"evidence"`
}
type historyView struct {
	Version      uint64 `json:"version"`
	TransitionID string `json:"transition_id"`
	Hash         string `json:"hash"`
}

func newSimulator() (*simulator, error) {
	store := &memoryStore{}
	entity, err := per.NewEntity(per.Config{
		Identity:      per.Identity{RootCID: "arkea-demo:logistics-network", NodeID: "node:demo-local", PeerID: "peer:demo-local"},
		Authority:     per.NewAuthority("demo-owner", map[string][]string{"demo-operator": {"experiment:commit"}}),
		Initial:       map[string]string{"scenario": "logistics-network", "status": "ready"},
		Authenticator: authenticator{}, Persister: store, Outbox: store,
	})
	if err != nil {
		return nil, err
	}
	return &simulator{entity: entity, store: store}, nil
}

func (s *simulator) run(includeEvidence bool) (response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	snapshot := s.entity.Snapshot()
	unknownValue := per.ZyrionIndeterminate
	mode := "missing evidence: route X-Y remains Indeterminate"
	if includeEvidence {
		unknownValue = per.ZyrionTrue
		mode = "additional evidence supplied: route X-Y is True"
	}
	facts := []arkea.ReasoningFact{
		{Statement: arkea.Statement{Subject: "warehouse-a", Predicate: "supplies", Object: "hub-b"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"demo:evidence:route-ab"}},
		{Statement: arkea.Statement{Subject: "hub-b", Predicate: "supplies", Object: "hub-c"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"demo:evidence:route-bc"}},
		{Statement: arkea.Statement{Subject: "hub-c", Predicate: "supplies", Object: "warehouse-d"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"demo:evidence:route-cd"}},
		{Statement: arkea.Statement{Subject: "warehouse-x", Predicate: "supplies", Object: "hub-y"}, Value: unknownValue, EvidenceCIDs: []string{"demo:evidence:route-xy-pending"}},
		{Statement: arkea.Statement{Subject: "hub-y", Predicate: "supplies", Object: "warehouse-z"}, Value: per.ZyrionTrue, EvidenceCIDs: []string{"demo:evidence:route-yz"}},
	}
	rule := arkea.InferenceRule{ID: "transitive-supply", Premises: []arkea.Pattern{
		{Subject: "$origin", Predicate: "supplies", Object: "$middle"},
		{Subject: "$middle", Predicate: "supplies", Object: "$destination"},
	}, Conclusion: arkea.Pattern{Subject: "$origin", Predicate: "supplies", Object: "$destination"}}
	result, err := arkea.Reason(context.Background(), arkea.ReasoningRequest{
		RootCID: s.entity.Identity().RootCID, ObservedVersion: snapshot.Version, Facts: facts, Rules: []arkea.InferenceRule{rule},
		Options: arkea.ReasoningOptions{MaxRounds: 8, MaxDerivations: 100, MaxEvaluations: 1000},
	})
	if err != nil {
		return response{}, err
	}
	external := per.ZyrionIndeterminate
	externalEvidence := []string{"demo:evidence:external-validation-pending"}
	if includeEvidence {
		external = per.ZyrionTrue
		externalEvidence = []string{"demo:evidence:external-route-inspection"}
	}
	assessments := []arkea.DimensionAssessment{
		{Dimension: arkea.DimensionInternal, Value: per.ZyrionTrue, Context: "rule and data contract", Rationale: "all supplied statements are structurally valid", EvidenceCIDs: []string{"demo:evidence:internal-check"}},
		{Dimension: arkea.DimensionRelational, Value: per.ZyrionTrue, Context: "transitive supply relation", Rationale: "the declared rule composes matching endpoints", EvidenceCIDs: []string{"demo:evidence:relational-check"}},
		{Dimension: arkea.DimensionExternal, Value: external, Context: "field verification", Rationale: "external inspection is either pending or supplied by the experiment toggle", EvidenceCIDs: externalEvidence},
	}
	validation, err := arkea.UnifyValidation(assessments)
	if err != nil {
		return response{}, err
	}

	transitionID := fmt.Sprintf("arkea-demo-run-%d", snapshot.Version+1)
	evidence, err := s.entity.RequestTransition(context.Background(), per.TransitionRequest{
		ID: transitionID, ActorID: "demo-operator", Capability: "experiment:commit", ExpectedVersion: snapshot.Version,
		Operation: setOperation{key: "last_experiment", value: mode},
	})
	if err != nil {
		return response{}, err
	}
	committed := s.entity.Snapshot()
	out := response{
		RootCID: string(s.entity.Identity().RootCID), NodeID: string(s.entity.Identity().NodeID),
		Version: committed.Version, PreviousVersion: snapshot.Version, TransitionHash: evidence.Hash,
		Rounds: result.Rounds, Evaluations: result.Evaluations, Truncated: result.Truncated,
		Contradictions: result.Contradictions, Mode: mode,
		Validation: validationView{Value: validation.Value.String(), Decision: decisionName(validation.Decision), Explanation: validation.Explanation},
	}
	derived := make(map[string]bool)
	for _, d := range result.Derivations {
		derived[fmt.Sprintf("%s|%s|%s", d.Conclusion.Statement.Subject, d.Conclusion.Statement.Predicate, d.Conclusion.Statement.Object)] = true
		premises := make([]arkea.Statement, 0, len(d.Premises))
		for _, p := range d.Premises {
			premises = append(premises, p.Statement)
		}
		out.Derivations = append(out.Derivations, derivationView{Rule: d.RuleID, Conclusion: d.Conclusion.Statement, Value: d.Conclusion.Value.String(), Premises: premises, Evidence: d.Conclusion.EvidenceCIDs})
	}
	for _, f := range result.Facts {
		out.Facts = append(out.Facts, factView{Statement: f.Statement, Value: f.Value.String(), Evidence: f.EvidenceCIDs, Derived: derived[fmt.Sprintf("%s|%s|%s", f.Statement.Subject, f.Statement.Predicate, f.Statement.Object)]})
	}
	for _, a := range validation.Assessments {
		out.Validation.Dimensions = append(out.Validation.Dimensions, dimensionView{Name: string(a.Dimension), Value: a.Value.String(), Context: a.Context, Evidence: a.EvidenceCIDs})
	}
	for _, h := range s.entity.History() {
		out.History = append(out.History, historyView{Version: h.ToVersion, TransitionID: h.TransitionID, Hash: h.Hash})
	}
	return out, nil
}

func decisionName(d arkea.ValidationDecision) string {
	switch d {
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

func main() {
	s, err := newSimulator()
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		data, err := web.ReadFile("web/index.html")
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(data)
	})
	mux.HandleFunc("/api/run", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		var input struct {
			IncludeEvidence bool `json:"include_evidence"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, context.Canceled) {
			http.Error(w, "invalid JSON body", 400)
			return
		}
		result, err := s.run(input.IncludeEvidence)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(result)
	})
	mux.HandleFunc("/api/state", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		state := struct {
			RootCID string `json:"root_cid"`
			Version uint64 `json:"version"`
			History int    `json:"history_count"`
			Last    string `json:"last_experiment"`
		}{RootCID: string(s.entity.Identity().RootCID), Version: s.entity.Snapshot().Version, History: len(s.entity.History())}
		state.Last, _ = s.entity.Snapshot().Value("last_experiment")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(state)
	})
	addr := "127.0.0.1:8789"
	log.Printf("ARKEA+PER visual simulator: http://%s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}
