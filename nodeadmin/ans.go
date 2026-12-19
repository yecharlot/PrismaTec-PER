package nodeadmin

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// handleANS exposes the local, network-scoped ANS registry. Records arrive
// already signed by their owner; the node never receives or stores private keys.
func (s *Server) handleANS(w http.ResponseWriter, r *http.Request) {
	if s.cfg.ANSRegistry == nil {
		http.Error(w, "ANS registry is not configured", http.StatusServiceUnavailable)
		return
	}
	switch {
	case r.URL.Path == "/api/v1/ans/global/publish" && r.Method == http.MethodPost:
		if s.cfg.ANSGlobal == nil {
			http.Error(w, "global ANS routing is not configured; set PER_ANS_BOOTSTRAP_PEERS", http.StatusServiceUnavailable)
			return
		}
		var record per.ANSRecord
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&record); err != nil {
			http.Error(w, "invalid ANS record JSON", http.StatusBadRequest)
			return
		}
		if err := s.cfg.ANSGlobal.Publish(r.Context(), record); err != nil {
			status := http.StatusUnprocessableEntity
			if errors.Is(err, per.ErrANSConflict) {
				status = http.StatusConflict
			}
			if errors.Is(err, per.ErrANSUnauthorized) {
				status = http.StatusForbidden
			}
			http.Error(w, "global ANS publish failed: "+err.Error(), status)
			return
		}
		writeJSON(w, map[string]any{"published": true, "scope": record.Scope, "name": record.Name, "root_cid": record.RootCID, "version": record.Version})
	case strings.HasPrefix(r.URL.Path, "/api/v1/ans/global/") && r.Method == http.MethodGet:
		if s.cfg.ANSGlobal == nil {
			http.Error(w, "global ANS routing is not configured; set PER_ANS_BOOTSTRAP_PEERS", http.StatusServiceUnavailable)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/api/v1/ans/global/")
		if name == "" || strings.Contains(name, "/") {
			http.NotFound(w, r)
			return
		}
		record, err := s.cfg.ANSGlobal.Resolve(r.Context(), name)
		if errors.Is(err, per.ErrANSNotFound) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "global ANS resolution failed: "+err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, record)
	case r.URL.Path == "/api/v1/ans/register" && r.Method == http.MethodPost:
		if strings.TrimSpace(s.cfg.ANSNetworkID) == "" {
			http.Error(w, "local ANS network is not configured", http.StatusServiceUnavailable)
			return
		}
		var record per.ANSRecord
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&record); err != nil {
			http.Error(w, "invalid ANS record JSON", http.StatusBadRequest)
			return
		}
		if record.Scope != per.ANSScopeLocal || record.NetworkID != s.cfg.ANSNetworkID {
			http.Error(w, "node admin accepts only records for its configured local ANS network", http.StatusForbidden)
			return
		}
		if err := s.cfg.ANSRegistry.Register(r.Context(), record); err != nil {
			status := http.StatusUnprocessableEntity
			if errors.Is(err, per.ErrANSConflict) {
				status = http.StatusConflict
			}
			if errors.Is(err, per.ErrANSUnauthorized) {
				status = http.StatusForbidden
			}
			http.Error(w, "ANS registration failed: "+err.Error(), status)
			return
		}
		writeJSON(w, map[string]any{
			"registered": true, "scope": record.Scope, "network_id": record.NetworkID,
			"name": record.Name, "root_cid": record.RootCID, "version": record.Version,
		})
	case strings.HasPrefix(r.URL.Path, "/api/v1/ans/") && r.Method == http.MethodGet:
		if strings.TrimSpace(s.cfg.ANSNetworkID) == "" {
			http.Error(w, "local ANS network is not configured", http.StatusServiceUnavailable)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/api/v1/ans/")
		if name == "" || strings.Contains(name, "/") {
			http.NotFound(w, r)
			return
		}
		record, err := s.cfg.ANSRegistry.Resolve(r.Context(), per.ANSScopeLocal, s.cfg.ANSNetworkID, name)
		if errors.Is(err, per.ErrANSNotFound) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "ANS resolution failed: "+err.Error(), http.StatusUnprocessableEntity)
			return
		}
		writeJSON(w, record)
	default:
		if r.URL.Path == "/api/v1/ans/register" {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		http.NotFound(w, r)
	}
}
