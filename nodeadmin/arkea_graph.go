package nodeadmin

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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

type arkeaStrictReadOnlyAuthenticator struct {
	proof    per.TransitionProofAuthenticator
	resolver per.TrustedActorKeyResolver
}

func (arkeaStrictReadOnlyAuthenticator) Authenticate(context.Context, string) error {
	return fmt.Errorf("PER entity is mounted read-only by the node explorer")
}

func (a arkeaStrictReadOnlyAuthenticator) AuthenticateTransition(ctx context.Context, root per.RootCID, request per.TransitionRequest) (per.TransitionAuthorization, error) {
	return per.TransitionAuthorization{}, fmt.Errorf("PER entity is mounted read-only by the node explorer")
}

func (a arkeaStrictReadOnlyAuthenticator) VerifyTransitionAuthorization(ctx context.Context, record per.Record) error {
	return a.proof.VerifyTransitionAuthorization(ctx, record)
}

func (a arkeaStrictReadOnlyAuthenticator) PublicKeyForActor(actorID string) (ed25519.PublicKey, bool) {
	return a.resolver.PublicKeyForActor(actorID)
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

type rootAuthorityPanelSummary struct {
	OwnerActorID          string                         `json:"owner_actor_id"`
	OwnerKeyFingerprint   string                         `json:"owner_key_fingerprint"`
	OwnerEpoch            uint64                         `json:"owner_epoch"`
	BootstrappedAtVersion uint64                         `json:"bootstrapped_at_version"`
	UpdatedAtVersion      uint64                         `json:"updated_at_version"`
	Delegations           []per.RootCapabilityDelegation `json:"delegations"`
}

type arkeaGraphEventSummary struct {
	EventID          string    `json:"event_id"`
	EventCID         string    `json:"event_cid"`
	PreviousEventID  string    `json:"previous_event_id,omitempty"`
	PreviousEventCID string    `json:"previous_event_cid,omitempty"`
	Sequence         uint64    `json:"sequence"`
	Kind             string    `json:"kind"`
	OccurredAt       time.Time `json:"occurred_at"`
	ObjectCount      int       `json:"object_count"`
	RelationCount    int       `json:"relation_count"`
	DerivationCount  int       `json:"derivation_count"`
	ObjectIDs        []string  `json:"object_ids,omitempty"`
	RelationIDs      []string  `json:"relation_ids,omitempty"`
}

const maxGraphEventSummaries = 200
const maxGraphEventIDs = 12

type arkeaGraphInspection struct {
	RootCID                   string                                `json:"root_cid"`
	RootAuthority             *rootAuthorityPanelSummary            `json:"root_authority,omitempty"`
	AuthorityVerification     string                                `json:"authority_verification"`
	EntityVersion             uint64                                `json:"entity_version"`
	ObjectCount               int                                   `json:"object_count"`
	RelationCount             int                                   `json:"relation_count"`
	DerivationCount           int                                   `json:"derivation_count"`
	ComputationalModels       []computationalModelProjectionSummary `json:"computational_models"`
	ComputationalModelDetails []per.ComputationalModel              `json:"computational_model_details"`
	ComputationalExecutions   []computationalExecutionSummary       `json:"computational_executions"`
	Graph                     arkea.IntellectualGraph               `json:"graph"`
	GraphEventCount           int                                   `json:"graph_event_count"`
	GraphEventsTruncated      bool                                  `json:"graph_events_truncated"`
	GraphEvents               []arkeaGraphEventSummary              `json:"graph_events"`
}

// recoverReadOnlyEntity mounts a locally persisted organism using a deny-all
// authenticator and an empty authority map. It can reconstruct and inspect
// committed history, but no caller can use this instance to commit a change.
func (s *Server) recoverReadOnlyEntity(ctx context.Context, rawRootCID string) (*per.Entity, per.EntityManifest, per.RootCID, string, error) {
	if s == nil || s.cfg.Store == nil || ctx == nil {
		return nil, per.EntityManifest{}, "", "", fmt.Errorf("PER entity inspection is unavailable")
	}
	root := per.RootCID(strings.TrimSpace(rawRootCID))
	if root == "" {
		return nil, per.EntityManifest{}, "", "", fmt.Errorf("root_cid is required")
	}
	manifest, err := s.cfg.Store.EntityManifest(ctx, root)
	if err != nil {
		return nil, per.EntityManifest{}, "", "", fmt.Errorf("load local PER entity manifest: %w", err)
	}
	baseConfig := per.Config{
		Identity: per.Identity{RootCID: root}, Authority: per.NewAuthority("", nil),
		Authenticator: arkeaReadOnlyAuthenticator{}, Persister: s.cfg.Store, Outbox: s.cfg.Store,
	}
	entity, err := per.RecoverEntity(ctx, baseConfig)
	authorityVerification := "legacy-integrity-only"
	if errors.Is(err, per.ErrStrictAuthorityRequired) {
		if s.cfg.TransitionAuthenticator == nil {
			return nil, per.EntityManifest{}, "", "", fmt.Errorf("RootCID authority history requires PER_TRANSITION_TRUSTED_KEYS_FILE and PER_ROOT_AUTHORITY_ANCHORS_FILE")
		}
		anchor, exists := s.cfg.RootAuthorityAnchors[string(root)]
		if !exists {
			return nil, per.EntityManifest{}, "", "", fmt.Errorf("RootCID authority bootstrap anchor is not configured for %s", root)
		}
		resolver, ok := any(s.cfg.TransitionAuthenticator).(per.TrustedActorKeyResolver)
		if !ok {
			return nil, per.EntityManifest{}, "", "", fmt.Errorf("configured transition authenticator cannot resolve trusted actor keys")
		}
		strictConfig := baseConfig
		strictConfig.Authenticator = arkeaStrictReadOnlyAuthenticator{proof: s.cfg.TransitionAuthenticator, resolver: resolver}
		strictConfig.RequireSignedTransitions = true
		strictConfig.RootAuthorityAnchor = &anchor
		entity, err = per.RecoverEntity(ctx, strictConfig)
		if err != nil {
			return nil, per.EntityManifest{}, "", "", fmt.Errorf("strict RootCID authority verification failed: %w", err)
		}
		authorityVerification = "strict-cryptographically-verified"
	} else if err != nil {
		return nil, per.EntityManifest{}, "", "", fmt.Errorf("recover PER entity snapshot: %w", err)
	}
	if entity.Snapshot().Version != manifest.Version || entity.Identity().RootCID != root {
		return nil, per.EntityManifest{}, "", "", fmt.Errorf("PER entity changed while being inspected; retry with a stable snapshot")
	}
	return entity, manifest, root, authorityVerification, nil
}

// inspectARKEAGraph returns the validated graph and execution summaries for one RootCID.
func (s *Server) inspectARKEAGraph(ctx context.Context, rawRootCID string) (arkeaGraphInspection, error) {
	entity, manifest, root, authorityVerification, err := s.recoverReadOnlyEntity(ctx, rawRootCID)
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
	events, err := graphStore.Events(ctx)
	if err != nil {
		return arkeaGraphInspection{}, fmt.Errorf("load validated ARKEA graph event history: %w", err)
	}
	result := arkeaGraphInspection{
		RootCID:                   string(root),
		AuthorityVerification:     authorityVerification,
		EntityVersion:             manifest.Version,
		ObjectCount:               len(graph.Objects),
		RelationCount:             len(graph.Relations),
		DerivationCount:           len(graph.Derivations),
		ComputationalModels:       make([]computationalModelProjectionSummary, 0),
		ComputationalModelDetails: make([]per.ComputationalModel, 0),
		Graph:                     graph,
		GraphEventCount:           len(events),
		GraphEventsTruncated:      len(events) > maxGraphEventSummaries,
		GraphEvents:               make([]arkeaGraphEventSummary, 0, min(len(events), maxGraphEventSummaries)),
	}
	start := 0
	if len(events) > maxGraphEventSummaries {
		start = len(events) - maxGraphEventSummaries
	}
	for _, event := range events[start:] {
		summary := arkeaGraphEventSummary{
			EventID: event.EventID, EventCID: event.EventCID,
			PreviousEventID: event.PreviousEventID, PreviousEventCID: event.PreviousEventCID,
			Sequence: event.Sequence, Kind: event.Kind, OccurredAt: event.OccurredAt,
			ObjectCount: len(event.Delta.Objects), RelationCount: len(event.Delta.Relations),
			DerivationCount: len(event.Delta.Derivations),
		}
		for i, object := range event.Delta.Objects {
			if i >= maxGraphEventIDs {
				break
			}
			summary.ObjectIDs = append(summary.ObjectIDs, object.ID)
		}
		for i, relation := range event.Delta.Relations {
			if i >= maxGraphEventIDs {
				break
			}
			summary.RelationIDs = append(summary.RelationIDs, relation.ID)
		}
		result.GraphEvents = append(result.GraphEvents, summary)
	}
	if encodedAuthority, exists := entity.Snapshot().Value(per.RootAuthorityStateKey); exists {
		var authority per.RootAuthorityState
		if err := json.Unmarshal([]byte(encodedAuthority), &authority); err != nil || authority.Validate() != nil {
			return arkeaGraphInspection{}, fmt.Errorf("decode validated RootCID authority state")
		}
		ownerKey, err := hex.DecodeString(authority.OwnerPublicKey)
		if err != nil {
			return arkeaGraphInspection{}, fmt.Errorf("decode RootCID owner public key")
		}
		fingerprint := sha256.Sum256(ownerKey)
		result.RootAuthority = &rootAuthorityPanelSummary{
			OwnerActorID:          authority.OwnerActorID,
			OwnerKeyFingerprint:   hex.EncodeToString(fingerprint[:]),
			OwnerEpoch:            authority.OwnerEpoch,
			BootstrappedAtVersion: authority.BootstrappedAtVersion,
			UpdatedAtVersion:      authority.UpdatedAtVersion,
			Delegations:           append([]per.RootCapabilityDelegation(nil), authority.Delegations...),
		}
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
