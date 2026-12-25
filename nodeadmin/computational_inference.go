package nodeadmin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

type computationalModelInferenceRequest struct {
	RootCID string             `json:"root_cid"`
	ModelID string             `json:"model_id"`
	Inputs  map[string]float64 `json:"inputs"`
}

type computationalModelInferenceResponse struct {
	RootCID               string                           `json:"root_cid"`
	AuthorityVerification string                           `json:"authority_verification"`
	EntityVersion         uint64                           `json:"entity_version"`
	Result                per.ComputationalInferenceResult `json:"result"`
}

// handleComputationalModelEvaluate evaluates a locally persisted model without
// committing state, changing weights, or requiring transition authority.
func (s *Server) handleComputationalModelEvaluate(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	var request computationalModelInferenceRequest
	if err := decoder.Decode(&request); err != nil {
		http.Error(w, "invalid inference request: "+err.Error(), http.StatusBadRequest)
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		http.Error(w, "inference request must contain one JSON object", http.StatusBadRequest)
		return
	}
	request.RootCID = strings.TrimSpace(request.RootCID)
	request.ModelID = strings.TrimSpace(request.ModelID)
	if request.RootCID == "" || request.ModelID == "" {
		http.Error(w, "root_cid and model_id are required", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	entity, manifest, root, authorityVerification, err := s.recoverReadOnlyEntity(ctx, request.RootCID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	model, exists, err := per.LoadComputationalModel(entity.Snapshot(), request.ModelID)
	if err != nil {
		http.Error(w, fmt.Sprintf("load computational model: %v", err), http.StatusUnprocessableEntity)
		return
	}
	if !exists {
		http.Error(w, "computational model not found", http.StatusNotFound)
		return
	}
	result, err := per.EvaluateComputationalModel(model, request.Inputs)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	writeJSON(w, computationalModelInferenceResponse{
		RootCID: string(root), AuthorityVerification: authorityVerification, EntityVersion: manifest.Version, Result: result,
	})
}
