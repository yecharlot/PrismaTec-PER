package per

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"path"
	"strings"
)

// ANSBlockReader retrieves an immutable content block by CID. The local
// IPFSStore implements this port; a future global provider adapter can satisfy
// it without changing ANS name or authority semantics.
type ANSBlockReader interface {
	GetBlock(context.Context, string) ([]byte, error)
}

// ANSRecordAuthorizer checks that the signed name record points to a currently
// legitimate PER organism/version. Signature verification alone is not enough
// to authorize serving an application.
type ANSRecordAuthorizer interface {
	AuthorizeANSRecord(context.Context, ANSRecord) error
}

// NewANSHTTPHandler exposes applications through /w/{name}.app.ans. Scope is
// explicit at construction time: local and global resolvers never fall through
// into each other. The caller supplies the PER authority check and content
// reader, so neither HTTP nor ANS can invent organism authority.
func NewANSHTTPHandler(registry *ANSRegistry, blocks ANSBlockReader, authorizer ANSRecordAuthorizer, scope ANSScope, networkID string) (http.Handler, error) {
	if registry == nil || blocks == nil || authorizer == nil ||
		(scope != ANSScopeLocal && scope != ANSScopeGlobal) ||
		(scope == ANSScopeLocal && networkID == "") ||
		(scope == ANSScopeGlobal && networkID != "") {
		return nil, ErrInvalidConfig
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/w/") {
			http.NotFound(w, r)
			return
		}
		remainder := strings.TrimPrefix(r.URL.Path, "/w/")
		segments := strings.SplitN(remainder, "/", 2)
		name := segments[0]
		if !strings.HasSuffix(name, ".app.ans") {
			http.NotFound(w, r)
			return
		}
		record, err := registry.Resolve(r.Context(), scope, networkID, name)
		if errors.Is(err, ErrANSNotFound) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "ANS resolution failed", http.StatusServiceUnavailable)
			return
		}
		if err := authorizer.AuthorizeANSRecord(r.Context(), record); err != nil {
			http.Error(w, "PER authorization failed", http.StatusForbidden)
			return
		}
		block, err := blocks.GetBlock(r.Context(), record.ContentCID)
		if err != nil {
			http.Error(w, "application content unavailable", http.StatusServiceUnavailable)
			return
		}
		files := make(map[string][]byte)
		if err := json.Unmarshal(block, &files); err != nil {
			// Compatibility path for a single-file HTML content block.
			files["index.html"] = block
		}
		fileName := "index.html"
		if len(segments) == 2 && segments[1] != "" {
			requested := segments[1]
			for _, part := range strings.Split(requested, "/") {
				if part == "." || part == ".." {
					http.NotFound(w, r)
					return
				}
			}
			fileName = strings.TrimPrefix(path.Clean("/"+requested), "/")
			if fileName == "" || fileName == "." {
				http.NotFound(w, r)
				return
			}
		}
		content, ok := files[fileName]
		if !ok {
			http.NotFound(w, r)
			return
		}
		contentType := mime.TypeByExtension(path.Ext(fileName))
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("ETag", fmt.Sprintf("\"%s\"", record.ContentCID))
		w.Header().Set("Cache-Control", "public, max-age=60")
		w.Header().Set("X-PER-RootCID", string(record.RootCID))
		w.Header().Set("X-PER-ANS-Version", fmt.Sprint(record.Version))
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write(content)
		}
	}), nil
}
