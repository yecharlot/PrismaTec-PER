package nodeadmin

import (
	"fmt"
	"io"
	"net/http"
	"strings"
)

const maxAdminBlockBytes = 4 << 20

type blockItem struct {
	CID     string `json:"cid"`
	Bytes   int    `json:"bytes,omitempty"`
	Pinned  bool   `json:"pinned"`
	Private bool   `json:"private"`
}

// handleBlocks exposes the active datastore catalog and CID-verified block
// transfer. Cloudflare-backed modes may share this namespace across nodes, so
// responses identify the storage scope instead of claiming node-local custody.
// It is mounted behind adminAuth, not a public IPFS gateway.

func (s *Server) blockStorageScope() string {\n\tswitch strings.ToLower(strings.TrimSpace(s.cfg.StorageMode)) {\n\tcase "cloudflare":\n\t\treturn "shared_backend"\n\tcase "mirror":\n\t\treturn "local_and_shared_backend"\n\tdefault:\n\t\treturn "node_local"\n\t}\n}\n\nfunc (s *Server) handleBlocks(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/api/v1/blocks" && r.Method == http.MethodGet:
		cids, err := s.cfg.Store.ListPinnedBlocks(r.Context())
		if err != nil {
			http.Error(w, "block catalog unavailable", http.StatusInternalServerError)
			return
		}
		items := make([]blockItem, 0, len(cids))
		for _, contentCID := range cids {
			content, err := s.cfg.Store.GetBlock(r.Context(), contentCID)
			if err != nil {
				http.Error(w, "block verification failed", http.StatusInternalServerError)
				return
			}
			private, err := s.cfg.Store.IsPrivateBlock(r.Context(), contentCID)
			if err != nil {
				http.Error(w, "block metadata unavailable", http.StatusInternalServerError)
				return
			}
			items = append(items, blockItem{CID: contentCID, Bytes: len(content), Pinned: true, Private: private})
		}
		writeJSON(w, map[string]any{"blocks": items, "count": len(items), "storage_scope": s.blockStorageScope()})
	case r.URL.Path == "/api/v1/blocks" && r.Method == http.MethodPost:
		if r.ContentLength > maxAdminBlockBytes {
			http.Error(w, "block exceeds 4 MiB limit", http.StatusRequestEntityTooLarge)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxAdminBlockBytes)
		content, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "cannot read block or block exceeds 4 MiB limit", http.StatusRequestEntityTooLarge)
			return
		}
		if len(content) == 0 {
			http.Error(w, "empty blocks are not accepted by the admin uploader", http.StatusBadRequest)
			return
		}
		contentCID, err := s.cfg.Store.PutBlock(r.Context(), content)
		if err != nil {
			http.Error(w, "block persistence failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, map[string]any{"cid": contentCID, "bytes": len(content), "pinned": true, "storage_scope": s.blockStorageScope()})
	case strings.HasPrefix(r.URL.Path, "/api/v1/blocks/"):
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/blocks/"), "/")
		if len(parts) == 2 && parts[1] == "pin" && r.Method == http.MethodPost {
			if err := s.cfg.Store.Pin(r.Context(), parts[0]); err != nil {
				http.Error(w, fmt.Sprintf("cannot pin block: %v", err), http.StatusNotFound)
				return
			}
			writeJSON(w, map[string]any{"cid": parts[0], "pinned": true, "storage_scope": s.blockStorageScope()})
			return
		}
		if len(parts) == 1 && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			content, err := s.cfg.Store.GetBlock(r.Context(), parts[0])
			if err != nil {
				http.Error(w, "block not found or CID verification failed", http.StatusNotFound)
				return
			}
			private, err := s.cfg.Store.IsPrivateBlock(r.Context(), parts[0])
			if err != nil {
				http.Error(w, "block metadata unavailable", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Length", fmt.Sprint(len(content)))
			w.Header().Set("ETag", "\""+parts[0]+"\"")
			w.Header().Set("X-PER-Private", fmt.Sprint(private))
			w.Header().Set("Content-Disposition", "attachment; filename=\""+parts[0]+"\"")
			if r.Method == http.MethodGet {
				_, _ = w.Write(content)
			}
			return
		}
		http.NotFound(w, r)
	default:
		if r.URL.Path == "/api/v1/blocks" {
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		http.NotFound(w, r)
	}
}
