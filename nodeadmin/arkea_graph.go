package nodeadmin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/yecharlot/PrismaTec-PER/arkea"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// arkeaReadOnlyAuthenticator deliberately rejects every attempted transition.
// The graph inspector reconstructs committed state but has no write authority.
type arkeaReadOnlyAuthenticator struct{}

func (arkeaReadOnlyAuthenticator) Authenticate(context.Context, string) error {
	return fmt.Errorf("PER entity is mounted read-only by the node explorer")
}

type computationalModelProjectionPayload struct {
	Model per.ComputationalModel `json:"model"`
}

type computationalModelProjectionSummary struct {
	ID            string `json:"id"`
	GraphVersion  uint64 `json:"graph_version"`
	ModelRevision uint64 `json:"model_revision"`
	ContentDigest string `json:"content_digest"`
	NodeCount     int    `json:"node_count"`
	SynapseCount  int    `json:"synapse_count"`
}

type computationalExecutionSummary struct {
	ID                string                           `json:"id"`
	ModelID           string                           `json:"model_id"`
	ModelRevision     uint64                           `json:"model_revision"`
	Revision          uint64                           `json:"revision"`
	Step              uint64                           `json:"step"`
	Status            per.ComputationalExecutionStatus `json:"status"`
	ContentDigest     string                           `json:"content_digest"`
	NeuronCount       int                              `json:"neuron_count"`
	SynapseCount      int                              `json:"synapse_count"`
	PendingPulseCount int                              `json:"pending_pulse_count"`
	PendingCauseCount int                              `json:"pending_cause_count"`
}

type arkeaGraphInspection struct {
	RootCID                   string                                `json:"root_cid"`
	EntityVersion             uint64                                `json:"entity_version"`
	ObjectCount               int                                   `json:"object_count"`
	RelationCount             int                                   `json:"relation_count"`
	DerivationCount           int                                   `json:"derivation_count"`
	ComputationalModels       []computationalModelProjectionSummary `json:"computational_models"`
	ComputationalModelDetails []per.ComputationalModel              `json:"computational_model_details"`
	ComputationalExecutions   []computationalExecutionSummary       `json:"computational_executions"`
	Graph                     arkea.IntellectualGraph               `json:"graph"`
}

// recoverReadOnlyEntity mounts a locally persisted organism using a deny-all
// authenticator and an empty authority map. It can reconstruct and inspect
// committed history, but no caller can use this instance to commit a change.
func (s *Server) recoverReadOnlyEntity(ctx context.Context, rawRootCID string) (*per.Entity, per.EntityManifest, per.RootCID, error) {
	if s == nil || s.cfg.Store == nil || ctx == nil {
		return nil, per.EntityManifest{}, "", fmt.Errorf("PER entity inspection is unavailable")
	}
	root := per.RootCID(strings.TrimSpace(rawRootCID))
	if root == "" {
		return nil, per.EntityManifest{}, "", fmt.Errorf("root_cid is required")
	}
	manifest, err := s.cfg.Store.EntityManifest(ctx, root)
	if err != nil {
		return nil, per.EntityManifest{}, "", fmt.Errorf("load local PER entity manifest: %w", err)
	}
	entity, err := per.RecoverEntity(ctx, per.Config{
		Identity:      per.Identity{RootCID: root},
		Authority:     per.NewAuthority("", nil),
		Authenticator: arkeaReadOnlyAuthenticator{},
		Persister:     s.cfg.Store,
		Outbox:        s.cfg.Store,
	})
	if err != nil {
		return nil, per.EntityManifest{}, "", fmt.Errorf("recover verified PER entity: %w", err)
	}
	if entity.Snapshot().Version != manifest.Version || entity.Identity().RootCID != root {
		return nil, per.EntityManifest{}, "", fmt.Errorf("PER entity changed while being inspected; retry with a stable snapshot")
	}
	return entity, manifest, root, nil
}

// inspectARKEAGraph returns the validated graph and execution summaries for one RootCID.
func (s *Server) inspectARKEAGraph(ctx context.Context, rawRootCID string) (arkeaGraphInspection, error) {
	entity, manifest, root, err := s.recoverReadOnlyEntity(ctx, rawRootCID)
	if err != nil {
		return arkeaGraphInspection{}, err
	}
	graphStore, err := arkea.NewPERIntellectualGraph(entity, s.cfg.Store, "per-node-read-only", "arkea:graph:read-only")
	if err != nil {
		return arkeaGraphInspection{}, err
	}
	graph, err := graphStore.Load(ctx)
	if err != nil {
		return arkeaGraphInspection{}, fmt.Errorf("load validated ARKEA graph: %w", err)
	}
	result := arkeaGraphInspection{
		RootCID:                   string(root),
		EntityVersion:             manifest.Version,
		ObjectCount:               len(graph.Objects),
		RelationCount:             len(graph.Relations),
		DerivationCount:           len(graph.Derivations),
		ComputationalModels:       make([]computationalModelProjectionSummary, 0),
		ComputationalModelDetails: make([]per.ComputationalModel, 0),
		Graph:                     graph,
	}
	projectionVersions := make(map[string]uint64)
	for _, object := range graph.Objects {
		if object.Kind != arkea.GraphObjectComputationalModel {
			continue
		}
		var payload computationalModelProjectionPayload
		if err := json.Unmarshal(object.Payload, &payload); err != nil {
			return arkeaGraphInspection{}, fmt.Errorf("decode computational model projection %q: %w", object.ID, err)
		}
		projectionVersions[payload.Model.ID] = object.Version
	}
	models, err := per.ListComputationalModels(entity.Snapshot())
	if err != nil {
		return arkeaGraphInspection{}, fmt.Errorf("load validated computational models: %w", err)
	}
	for _, model := range models {
		result.ComputationalModels = append(result.ComputationalModels, computationalModelProjectionSummary{
			ID: model.ID, GraphVersion: projectionVersions[model.ID], ModelRevision: model.Revision,
			ContentDigest: model.ContentDigest, NodeCount: len(model.Nodes), SynapseCount: len(model.Synapses),
		})
		result.ComputationalModelDetails = append(result.ComputationalModelDetails, model)
	}
	executions, err := per.ListComputationalExecutions(entity.Snapshot())
	if err != nil {
		return arkeaGraphInspection{}, fmt.Errorf("load validated computational executions: %w", err)
	}
	result.ComputationalExecutions = make([]computationalExecutionSummary, 0, len(executions))
	for _, execution := range executions {
		pendingCauses := 0
		for _, neuron := range execution.Neurons {
			pendingCauses += len(neuron.PendingCauses)
		}
		result.ComputationalExecutions = append(result.ComputationalExecutions, computationalExecutionSummary{
			ID: execution.ID, ModelID: execution.ModelID, ModelRevision: execution.ModelRevision,
			Revision: execution.Revision, Step: execution.Step, Status: execution.Status,
			ContentDigest: execution.ContentDigest, NeuronCount: len(execution.Neurons),
			SynapseCount: len(execution.Synapses), PendingPulseCount: len(execution.PendingPulses),
			PendingCauseCount: pendingCauses,
		})
	}
	return result, nil
}

func (s *Server) handleARKEAGraph(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	root := strings.TrimSpace(r.URL.Query().Get("root_cid"))
	if root == "" {
		http.Error(w, "root_cid is required", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	result, err := s.inspectARKEAGraph(ctx, root)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	writeJSON(w, result)
}
