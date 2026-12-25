package nodeadmin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

var errComputationalExecutionNotFound = errors.New("computational execution not found")

type computationalExecutionPreview struct {
	Source                string                      `json:"source"`
	NextExecution         per.ComputationalExecution  `json:"next_execution"`
	StepResult            per.ComputationalStepResult `json:"step_result"`
	AuthorityVerification string                      `json:"authority_verification"`
}

type computationalExecutionPreviewInput struct {
	RootCID     string                      `json:"root_cid,omitempty"`
	ExecutionID string                      `json:"execution_id,omitempty"`
	Execution   *per.ComputationalExecution `json:"execution,omitempty"`
}

// previewComputationalStep advances either a verified locally persisted
// execution or a caller-supplied checkpoint. It never writes to the PER store.
func (s *Server) previewComputationalStep(ctx context.Context, rootCID, executionID string, supplied *per.ComputationalExecution) (computationalExecutionPreview, error) {
	var execution per.ComputationalExecution
	source := "supplied-checkpoint"
	authorityVerification := "caller-supplied-checkpoint-unverified"
	if supplied != nil {
		if strings.TrimSpace(rootCID) != "" || strings.TrimSpace(executionID) != "" {
			return computationalExecutionPreview{}, fmt.Errorf("supply either execution or root_cid/execution_id, not both")
		}
		execution = *supplied
	} else {
		if strings.TrimSpace(rootCID) == "" || strings.TrimSpace(executionID) == "" {
			return computationalExecutionPreview{}, fmt.Errorf("root_cid and execution_id are required")
		}
		entity, _, _, verifiedAuthority, err := s.recoverReadOnlyEntity(ctx, rootCID)
		if err != nil {
			return computationalExecutionPreview{}, err
		}
		authorityVerification = verifiedAuthority
		var exists bool
		execution, exists, err = per.LoadComputationalExecution(entity.Snapshot(), executionID)
		if err != nil {
			return computationalExecutionPreview{}, err
		}
		if !exists {
			return computationalExecutionPreview{}, fmt.Errorf("%w: %s", errComputationalExecutionNotFound, executionID)
		}
		source = "local-persisted-checkpoint"
	}

	next, result, err := per.AdvanceComputationalExecution(execution)
	if err != nil {
		return computationalExecutionPreview{}, err
	}
	return computationalExecutionPreview{
		Source:                source,
		NextExecution:         next,
		StepResult:            result,
		AuthorityVerification: authorityVerification,
	}, nil
}

func (s *Server) handleARKEAExecutionPreviewStep(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var input computationalExecutionPreviewInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		http.Error(w, "invalid JSON or checkpoint exceeds 4 MiB", http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		http.Error(w, "request must contain one JSON object", http.StatusBadRequest)
		return
	}
	if input.Execution == nil && (strings.TrimSpace(input.RootCID) == "" || strings.TrimSpace(input.ExecutionID) == "") {
		http.Error(w, "root_cid and execution_id are required", http.StatusBadRequest)
		return
	}
	if input.Execution != nil && (strings.TrimSpace(input.RootCID) != "" || strings.TrimSpace(input.ExecutionID) != "") {
		http.Error(w, "supply execution or root_cid/execution_id, not both", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	preview, err := s.previewComputationalStep(ctx, input.RootCID, input.ExecutionID, input.Execution)
	if err != nil {
		if errors.Is(err, errComputationalExecutionNotFound) {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	writeJSON(w, preview)
}
