package nodeadmin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	datastore "github.com/ipfs/go-datastore"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// handleEntities exposes RootCID-scoped manifest inspection, publication and
// complete DAG recovery. Every route is mounted behind adminAuth.
func (s *Server) handleEntities(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/entities/"), "/"), "/")
	if len(parts) == 0 || strings.TrimSpace(parts[0]) == "" || len(parts[0]) > 256 {
		http.Error(w, "valid root_cid is required", http.StatusBadRequest)
		return
	}
	root := per.RootCID(parts[0])

	switch {
	case len(parts) == 1 && r.Method == http.MethodGet:
		manifest, err := s.cfg.Store.EntityManifest(r.Context(), root)
		if err != nil {
			writeEntitySyncError(w, err)
			return
		}
		writeJSON(w, entityManifestResponse(manifest, s.blockStorageScope(), "local"))
	case len(parts) == 2 && parts[1] == "provide" && r.Method == http.MethodPost:
		if s.cfg.EntitySync == nil {
			http.Error(w, "entity synchronization is not configured", http.StatusServiceUnavailable)
			return
		}
		if err := s.cfg.EntitySync.ProvideEntity(r.Context(), root); err != nil {
			writeEntitySyncError(w, err)
			return
		}
		manifest, err := s.cfg.Store.EntityManifest(r.Context(), root)
		if err != nil {
			writeEntitySyncError(w, err)
			return
		}
		result := entityManifestResponse(manifest, s.blockStorageScope(), "published")
		result["published"] = true
		if s.cfg.Host != nil {
			result["provider_peer_id"] = s.cfg.Host.ID().String()
		}
		writeJSON(w, result)
	case len(parts) == 2 && parts[1] == "sync" && r.Method == http.MethodPost:
		if s.cfg.EntitySync == nil {
			http.Error(w, "entity synchronization is not configured", http.StatusServiceUnavailable)
			return
		}
		manifest, err := s.cfg.EntitySync.SyncEntity(r.Context(), root)
		if err != nil {
			writeEntitySyncError(w, err)
			return
		}
		result := entityManifestResponse(manifest, s.blockStorageScope(), "recovered")
		result["recovered"] = true
		result["atomic_install"] = true
		writeJSON(w, result)
	default:
		if len(parts) == 1 || (len(parts) == 2 && (parts[1] == "provide" || parts[1] == "sync")) {
			w.Header().Set("Allow", map[string]string{
				"inspect": http.MethodGet, "provide": http.MethodPost, "sync": http.MethodPost,
			}[func() string {
				if len(parts) == 1 {
					return "inspect"
				}
				return parts[1]
			}()])
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		http.NotFound(w, r)
	}
}

func entityManifestResponse(manifest per.EntityManifest, storageScope, operation string) map[string]any {
	return map[string]any{
		"root_cid":        string(manifest.RootCID),
		"version":         manifest.Version,
		"head_commit_cid": manifest.HeadCommitCID,
		"evidence_hash":   manifest.EvidenceHash,
		"signer_peer_id":  manifest.SignerPeerID,
		"schema_version":  manifest.SchemaVersion,
		"operation":       operation,
		"storage_scope":   storageScope,
	}
}

func writeEntitySyncError(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway
	switch {
	case errors.Is(err, datastore.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, per.ErrCustodyUnauthorized):
		status = http.StatusForbidden
	case errors.Is(err, per.ErrStaleVersion):
		status = http.StatusConflict
	case errors.Is(err, per.ErrCorruptRecord):
		status = http.StatusUnprocessableEntity
	case errors.Is(err, context.Canceled):
		status = 499
	case errors.Is(err, context.DeadlineExceeded):
		status = http.StatusGatewayTimeout
	}
	http.Error(w, fmt.Sprintf("entity operation failed: %v", err), status)
}

func entityRootArgument(args map[string]json.RawMessage) (per.RootCID, error) {
	var raw string
	if err := json.Unmarshal(args["root_cid"], &raw); err != nil || strings.TrimSpace(raw) == "" || len(raw) > 256 {
		return "", fmt.Errorf("valid root_cid is required")
	}
	return per.RootCID(strings.TrimSpace(raw)), nil
}
