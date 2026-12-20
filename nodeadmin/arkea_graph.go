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

type arkeaGraphInspection struct {
	RootCID             string                                `json:"root_cid"`
	EntityVersion       uint64                                `json:"entity_version"`
	ObjectCount         int                                   `json:"object_count"`
	RelationCount       int                                   `json:"relation_count"`
	DerivationCount     int                                   `json:"derivation_count"`
	ComputationalModels []computationalModelProjectionSummary `json:"computational_models"`
	Graph               arkea.IntellectualGraph               `json:"graph"`
}

// inspectARKEAGraph mounts a locally persisted organism using a deny-all
// authenticator and an empty authority map. It can reconstruct and inspect
// committed history, but no caller can use this instance to commit a change.
func (s *Server) inspectARKEAGraph(ctx context.Context, rawRootCID string) (arkeaGraphInspection, error) {
	if s == nil || s.cfg.Store == nil || ctx == nil {
		return arkeaGraphInspection{}, fmt.Errorf("ARKEA graph inspection is unavailable")
	}
	root := per.RootCID(strings.TrimSpace(rawRootCID))
	if root == "" {
		return arkeaGraphInspection{}, fmt.Errorf("root_cid is required")
	}
	manifest, err := s.cfg.Store.EntityManifest(ctx, root)
	if err != nil {
		return arkeaGraphInspection{}, fmt.Errorf("load local PER entity manifest: %w", err)
	}
	entity, err := per.RecoverEntity(ctx, per.Config{
		Identity:      per.Identity{RootCID: root},
		Authority:     per.NewAuthority("", nil),
		Authenticator: arkeaReadOnlyAuthenticator{},
		Persister:     s.cfg.Store,
		Outbox:        s.cfg.Store,
	})
	if err != nil {
		return arkeaGraphInspection{}, fmt.Errorf("recover verified PER entity: %w", err)
	}
	if entity.Snapshot().Version != manifest.Version || entity.Identity().RootCID != root {
		return arkeaGraphInspection{}, fmt.Errorf("PER entity changed while its ARKEA graph was being inspected; retry with a stable snapshot")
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
		RootCID:             string(root),
		EntityVersion:       manifest.Version,
		ObjectCount:         len(graph.Objects),
		RelationCount:       len(graph.Relations),
		DerivationCount:     len(graph.Derivations),
		ComputationalModels: make([]computationalModelProjectionSummary, 0),
		Graph:               graph,
	}
	for _, object := range graph.Objects {
		if object.Kind != arkea.GraphObjectComputationalModel {
			continue
		}
		var payload computationalModelProjectionPayload
		if err := json.Unmarshal(object.Payload, &payload); err != nil {
			return arkeaGraphInspection{}, fmt.Errorf("decode computational model projection %q: %w", object.ID, err)
		}
		result.ComputationalModels = append(result.ComputationalModels, computationalModelProjectionSummary{
			ID:            payload.Model.ID,
			GraphVersion:  object.Version,
			ModelRevision: payload.Model.Revision,
			ContentDigest: payload.Model.ContentDigest,
			NodeCount:     len(payload.Model.Nodes),
			SynapseCount:  len(payload.Model.Synapses),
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
