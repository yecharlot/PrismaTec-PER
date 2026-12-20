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

	"github.com/libp2p/go-libp2p/core/peer"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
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

func (s *Server) blockStorageScope() string {
	switch strings.ToLower(strings.TrimSpace(s.cfg.StorageMode)) {
	case "cloudflare":
		return "shared_backend"
	case "mirror":
		return "local_and_shared_backend"
	default:
		return "node_local"
	}
}

func (s *Server) providerPeerDetails(ids []peer.ID) []map[string]any {
	details := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		addresses := make([]string, 0)
		if s.cfg.Host != nil {
			for _, address := range s.cfg.Host.Peerstore().Addrs(id) {
				addresses = append(addresses, address.String())
			}
		}
		details = append(details, map[string]any{"peer_id": id.String(), "addresses": addresses})
	}
	return details
}

func (s *Server) probePublicCID(ctx context.Context, contentCID string) (per.CommunicationCapabilities, error) {
	if s.cfg.PublicCIDProber == nil {
		return per.CommunicationCapabilities{}, fmt.Errorf("public provider discovery is not configured")
	}
	return s.cfg.PublicCIDProber.ProbePublicCID(ctx, contentCID)
}

func (s *Server) retrievePublicBlock(ctx context.Context, contentCID string) (map[string]any, error) {
	if s.cfg.PublicBlockFetcher == nil {
		return nil, fmt.Errorf("public Bitswap retrieval is not configured")
	}
	private, err := s.cfg.Store.IsPrivateBlock(ctx, contentCID)
	if err != nil {
		return nil, err
	}
	if private {
		return nil, per.ErrPrivateBlockRequired
	}
	if local, err := s.cfg.Store.GetPublicBlock(ctx, contentCID); err == nil {
		return map[string]any{"cid": contentCID, "bytes": len(local), "retrieved": false, "source": "already_local", "storage_scope": s.blockStorageScope()}, nil
	}
	content, err := s.cfg.PublicBlockFetcher.GetBlock(ctx, contentCID)
	if err != nil {
		return nil, err
	}
	if len(content) == 0 || len(content) > maxAdminBlockBytes {
		return nil, fmt.Errorf("retrieved block size is outside the admin limit")
	}
	actualCID, err := per.ContentCID(content)
	if err != nil || actualCID != contentCID {
		return nil, fmt.Errorf("retrieved block failed CID verification")
	}
	storedCID, err := s.cfg.Store.PutBlock(ctx, content)
	if err != nil {
		return nil, err
	}
	if storedCID != contentCID {
		return nil, fmt.Errorf("stored block CID differs from requested CID")
	}
	return map[string]any{"cid": contentCID, "bytes": len(content), "retrieved": true, "source": "public_amino_dht+native_bitswap", "pinned": true, "storage_scope": s.blockStorageScope()}, nil
}

func (s *Server) retrieveBlockFromPeer(ctx context.Context, contentCID, rawPeerID string) (map[string]any, error) {
	if strings.TrimSpace(contentCID) == "" {
		return nil, fmt.Errorf("cid is required")
	}
	if len(contentCID) > 256 {
		return nil, fmt.Errorf("cid is too long")
	}
	private, err := s.cfg.Store.IsPrivateBlock(ctx, contentCID)
	if err != nil {
		return nil, err
	}
	if private {
		return nil, per.ErrPrivateBlockRequired
	}
	if local, err := s.cfg.Store.GetPublicBlock(ctx, contentCID); err == nil {
		return map[string]any{
			"cid": contentCID, "bytes": len(local), "retrieved": false,
			"source": "already_local", "peer_id": strings.TrimSpace(rawPeerID),
			"storage_scope": s.blockStorageScope(),
		}, nil
	}
	providerID, err := peer.Decode(strings.TrimSpace(rawPeerID))
	if err != nil {
		return nil, fmt.Errorf("invalid peer_id: %w", err)
	}
	retriever, ok := s.cfg.EntitySync.(interface {
		FetchBlockFromPeer(context.Context, peer.ID, string) ([]byte, error)
	})
	if !ok {
		return nil, fmt.Errorf("direct PER peer block exchange is not configured")
	}
	content, err := retriever.FetchBlockFromPeer(ctx, providerID, contentCID)
	if err != nil {
		return nil, err
	}
	actualCID, err := per.ContentCID(content)
	if err != nil || actualCID != contentCID {
		return nil, fmt.Errorf("peer block failed CID verification")
	}
	storedCID, err := s.cfg.Store.PutBlock(ctx, content)
	if err != nil {
		return nil, err
	}
	if storedCID != contentCID {
		return nil, fmt.Errorf("stored block CID differs from requested CID")
	}
	return map[string]any{
		"cid": contentCID, "bytes": len(content), "retrieved": true,
		"source": "explicit_per_peer_exchange", "peer_id": providerID.String(),
		"pinned": true, "storage_scope": s.blockStorageScope(),
	}, nil
}

func (s *Server) handleBlocks(w http.ResponseWriter, r *http.Request) {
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
		if len(parts) == 2 && parts[1] == "providers" && r.Method == http.MethodGet {
			capabilities, err := s.probePublicCID(r.Context(), parts[0])
			if err != nil {
				http.Error(w, "public provider lookup failed: "+err.Error(), http.StatusBadGateway)
				return
			}
			writeJSON(w, map[string]any{
				"cid":                          parts[0],
				"provider_record_count":        capabilities.IPFSProviderRecords,
				"provider_records":             s.providerPeerDetails(capabilities.ProviderRecordPeers),
				"reachable_provider_count":     capabilities.ReachableProviders,
				"reachable_providers":          s.providerPeerDetails(capabilities.ReachableProviderPeers),
				"bitswap_compatible_providers": s.providerPeerDetails(capabilities.BitswapProviders),
				"per_exchange_providers":       s.providerPeerDetails(capabilities.PERProviders),
				"private_per_providers":        s.providerPeerDetails(capabilities.PrivatePERProviders),
				"global_discovery":             capabilities.GlobalDiscovery,
				"global_exchange":              capabilities.GlobalExchange,
				"observed_at":                  capabilities.ObservedAt,
				"expires_at":                   capabilities.ExpiresAt,
			})
			return
		}
		if len(parts) == 2 && parts[1] == "retrieve" && r.Method == http.MethodPost {
			result, err := s.retrievePublicBlock(r.Context(), parts[0])
			if err != nil {
				status := http.StatusBadGateway
				if errors.Is(err, per.ErrPrivateBlockRequired) {
					status = http.StatusForbidden
				}
				http.Error(w, "public block retrieval failed: "+err.Error(), status)
				return
			}
			writeJSON(w, result)
			return
		}
		if len(parts) == 2 && parts[1] == "retrieve-from-peer" && r.Method == http.MethodPost {
			var input struct {
				PeerID string `json:"peer_id"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input); err != nil {
				http.Error(w, "invalid JSON", http.StatusBadRequest)
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
			defer cancel()
			result, err := s.retrieveBlockFromPeer(ctx, parts[0], input.PeerID)
			if err != nil {
				status := http.StatusBadGateway
				if errors.Is(err, per.ErrPrivateBlockRequired) {
					status = http.StatusForbidden
				}
				http.Error(w, "direct PER peer retrieval failed: "+err.Error(), status)
				return
			}
			writeJSON(w, result)
			return
		}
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
