package nodeadmin

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	host "github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const ControlActorID = "per-node-admin"

type routingStatus interface {
	RoutingTableSize() int
}

type PublicCIDProber interface {
	ProbePublicCID(context.Context, string) (per.CommunicationCapabilities, error)
}

type PublicBlockFetcher interface {
	GetBlock(context.Context, string) ([]byte, error)
}

type EntitySynchronizer interface {
	ProvideEntity(context.Context, per.RootCID) error
	SyncEntity(context.Context, per.RootCID) (per.EntityManifest, error)
}

type Config struct {
	Host                    host.Host
	Router                  routingStatus
	Store                   *per.IPFSStore
	PublicCIDProber         PublicCIDProber
	PublicBlockFetcher      PublicBlockFetcher
	EntitySync              EntitySynchronizer
	ANSRegistry             *per.ANSRegistry
	ANSNetworkID            string
	ANSGlobal               *per.ANSGlobalDiscovery
	Entity                  *per.Entity
	ActorID                 string
	DataDir                 string
	StorageMode             string
	DHTStorageMode          string
	AdminToken              string
	MCPToken                string
	TransitionAuthenticator per.TransitionProofAuthenticator
	RootAuthorityAnchors    map[string]per.RootAuthorityAnchor
	AllowedOrigin           string
	StartedAt               time.Time
}

type Server struct {
	cfg Config
}

type controlActorAuthenticator struct{}

func (controlActorAuthenticator) Authenticate(_ context.Context, actorID string) error {
	if actorID != ControlActorID {
		return fmt.Errorf("unknown PER node control actor")
	}
	return nil
}

// RecoverControlEntity creates or recovers the node's own administrative PER
// entity. Its RootCID is deterministically derived from the persistent node
// identity seed; it remains distinct from both NodeID and PeerID.
func RecoverControlEntity(ctx context.Context, store *per.IPFSStore, peerID, identitySeed string) (*per.Entity, error) {
	if ctx == nil || store == nil || strings.TrimSpace(peerID) == "" || strings.TrimSpace(identitySeed) == "" {
		return nil, per.ErrInvalidConfig
	}
	rootCID, err := per.ContentCID([]byte("prismatec-per-node-admin-v1:" + identitySeed))
	if err != nil {
		return nil, err
	}
	config := per.Config{
		Identity: per.Identity{
			RootCID: per.RootCID(rootCID),
			NodeID:  per.NodeID("node-admin:" + peerID),
			PeerID:  per.PeerID(peerID),
		},
		Authority:     per.NewAuthority(ControlActorID, nil),
		Initial:       map[string]string{"node.admin.schema": "1"},
		Authenticator: controlActorAuthenticator{},
		Persister:     store,
		Outbox:        store,
	}
	return per.RecoverEntity(ctx, config)
}

func New(cfg Config) (*Server, error) {
	if cfg.Host == nil || cfg.Router == nil || cfg.Store == nil || cfg.Entity == nil {
		return nil, fmt.Errorf("PER node admin requires host, DHT router, IPFS store and recovered control entity")
	}
	if cfg.ActorID != ControlActorID {
		return nil, fmt.Errorf("PER node admin actor is not authorized")
	}
	if len(cfg.AdminToken) < 32 || len(cfg.MCPToken) < 32 {
		return nil, fmt.Errorf("PER admin and MCP tokens must each contain at least 32 characters")
	}
	if cfg.StartedAt.IsZero() {
		cfg.StartedAt = time.Now().UTC()
	}
	return &Server{cfg: cfg}, nil
}

func bearerMatches(r *http.Request, expected string) bool {
	value := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(value, "Bearer ") {
		return false
	}
	provided := strings.TrimSpace(strings.TrimPrefix(value, "Bearer "))
	return len(provided) == len(expected) && subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1
}

func (s *Server) adminAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !bearerMatches(r, s.cfg.AdminToken) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(dashboardHTML))
	})

	api := http.NewServeMux()
	api.HandleFunc("/api/v1/status", s.handleStatus)
	api.HandleFunc("/api/v1/blocks", s.handleBlocks)
	api.HandleFunc("/api/v1/blocks/", s.handleBlocks)
	api.HandleFunc("/api/v1/entities/", s.handleEntities)
	api.HandleFunc("/api/v1/ans/", s.handleANS)
	api.HandleFunc("/api/v1/ans/register", s.handleANS)
	api.HandleFunc("/api/v1/peers", s.handlePeers)
	api.HandleFunc("/api/v1/peers/connect", s.handleConnectPeer)
	api.HandleFunc("/api/v1/peers/disconnect", s.handleDisconnectPeer)
	api.HandleFunc("/api/v1/lispai/state", s.handleLispState)
	api.HandleFunc("/api/v1/lispai/evaluate", s.handleLispEvaluate)
	api.HandleFunc("/api/v1/lispai/stage", s.handleLispStage)
	api.HandleFunc("/api/v1/lispai/commit", s.handleLispCommit)
	api.HandleFunc("/api/v1/aos/stage", s.handleAOSStage)
	api.HandleFunc("/api/v1/aos/activate", s.handleAOSActivate)
	api.HandleFunc("/api/v1/aos/active", s.handleAOSActive)
	api.HandleFunc("/api/v1/arkea/graph", s.handleARKEAGraph)
	api.HandleFunc("/api/v1/computational-models/evaluate", s.handleComputationalModelEvaluate)
	api.HandleFunc("/api/v1/arkea/execution/preview-step", s.handleARKEAExecutionPreviewStep)
	mux.Handle("/api/", s.adminAuth(api))
	return mux
}

type statusResponse struct {
	Status            string   `json:"status"`
	PeerID            string   `json:"peer_id"`
	RootCID           string   `json:"root_cid"`
	Version           uint64   `json:"version"`
	AOSDefinitionCID  string   `json:"aos_definition_cid,omitempty"`
	Addresses         []string `json:"addresses"`
	ConnectedPeers    int      `json:"connected_peers"`
	RoutingTablePeers int      `json:"routing_table_peers"`
	StorageMode       string   `json:"storage_mode"`
	DHTStorageMode    string   `json:"dht_storage_mode"`
	DataDir           string   `json:"data_dir"`
	UptimeSeconds     int64    `json:"uptime_seconds"`
}

func (s *Server) status() statusResponse {
	addresses := make([]string, 0, len(s.cfg.Host.Addrs()))
	for _, address := range s.cfg.Host.Addrs() {
		addresses = append(addresses, address.String())
	}
	snapshot := s.cfg.Entity.Snapshot()
	identity := s.cfg.Entity.Identity()
	return statusResponse{
		Status:            "running",
		PeerID:            s.cfg.Host.ID().String(),
		RootCID:           string(identity.RootCID),
		Version:           snapshot.Version,
		AOSDefinitionCID:  s.cfg.Entity.AOSDefinitionCID(),
		Addresses:         addresses,
		ConnectedPeers:    len(s.cfg.Host.Network().Peers()),
		RoutingTablePeers: s.cfg.Router.RoutingTableSize(),
		StorageMode:       s.cfg.StorageMode,
		DHTStorageMode:    s.cfg.DHTStorageMode,
		DataDir:           s.cfg.DataDir,
		UptimeSeconds:     int64(time.Since(s.cfg.StartedAt).Seconds()),
	}
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(value)
}

func requireMethod(w http.ResponseWriter, r *http.Request, want string) bool {
	if r.Method != want {
		w.Header().Set("Allow", want)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	return true
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if requireMethod(w, r, http.MethodGet) {
		writeJSON(w, s.status())
	}
}

func (s *Server) peerList() []map[string]string {
	peers := s.cfg.Host.Network().Peers()
	out := make([]map[string]string, 0, len(peers))
	for _, id := range peers {
		info := s.cfg.Host.Peerstore().PeerInfo(id)
		addresses := make([]string, 0, len(info.Addrs))
		for _, address := range info.Addrs {
			addresses = append(addresses, address.String())
		}
		out = append(out, map[string]string{
			"peer_id":   id.String(),
			"addresses": strings.Join(addresses, ", "),
		})
	}
	return out
}

func (s *Server) handlePeers(w http.ResponseWriter, r *http.Request) {
	if requireMethod(w, r, http.MethodGet) {
		writeJSON(w, map[string]any{"peers": s.peerList()})
	}
}

func (s *Server) connectPeer(ctx context.Context, address string) (string, error) {
	parsed, err := ma.NewMultiaddr(strings.TrimSpace(address))
	if err != nil {
		return "", err
	}
	info, err := peer.AddrInfoFromP2pAddr(parsed)
	if err != nil {
		return "", err
	}
	if err := s.cfg.Host.Connect(ctx, *info); err != nil {
		return "", err
	}
	return info.ID.String(), nil
}

func (s *Server) handleConnectPeer(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var input struct {
		Address string `json:"address"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&input); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	id, err := s.connectPeer(ctx, input.Address)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, map[string]any{"connected": id})
}

func (s *Server) disconnectPeer(raw string) (string, error) {
	id, err := peer.Decode(strings.TrimSpace(raw))
	if err != nil {
		return "", err
	}
	if err := s.cfg.Host.Network().ClosePeer(id); err != nil {
		return "", err
	}
	return id.String(), nil
}

func (s *Server) handleDisconnectPeer(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var input struct {
		PeerID string `json:"peer_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	id, err := s.disconnectPeer(input.PeerID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]any{"disconnected": id})
}

type lispInput struct {
	Source string `json:"source"`
}

type lispResult struct {
	Value     string             `json:"value"`
	Proposals []per.LispProposal `json:"proposals"`
}

func evaluateLisp(ctx context.Context, source string) (lispResult, error) {
	return evaluateLispWithMemory(ctx, source, nil)
}

func evaluateLispWithMemory(ctx context.Context, source string, memory map[string]string) (lispResult, error) {
	if strings.TrimSpace(source) == "" {
		return lispResult{}, fmt.Errorf("LispAI source is required")
	}
	form, err := per.ParseLispValue(source, per.DefaultLispParseOptions())
	if err != nil {
		return lispResult{}, err
	}
	options := per.DefaultLispEvalOptions()
	options.Memory = memory
	evaluation, err := per.EvaluateLisp(ctx, form, per.NewLispEnvironment(nil), options)
	if err != nil {
		return lispResult{}, err
	}
	value, err := per.FormatLispValue(evaluation.Value)
	if err != nil {
		return lispResult{}, err
	}
	return lispResult{Value: value, Proposals: evaluation.Proposals}, nil
}

func decodeLisp(w http.ResponseWriter, r *http.Request) (string, bool) {
	var input lispInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input); err != nil {
		http.Error(w, "invalid JSON or source too large", http.StatusBadRequest)
		return "", false
	}
	return input.Source, true
}

func (s *Server) handleLispState(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	snapshot := s.cfg.Entity.Snapshot()
	writeJSON(w, map[string]any{
		"root_cid":       string(s.cfg.Entity.Identity().RootCID),
		"version":        snapshot.Version,
		"state":          snapshot.Data(),
		"history_length": len(s.cfg.Entity.History()),
	})
}

func (s *Server) handleLispEvaluate(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	source, ok := decodeLisp(w, r)
	if !ok {
		return
	}
	snapshot := s.cfg.Entity.Snapshot()
	result, err := evaluateLispWithMemory(r.Context(), source, snapshot.Data())
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	writeJSON(w, map[string]any{
		"mode": "dry_run", "result": result,
		"expected_version": snapshot.Version, "committed": false,
	})
}

func (s *Server) stageLisp(ctx context.Context, source string) (map[string]any, error) {
	snapshot := s.cfg.Entity.Snapshot()
	result, err := evaluateLispWithMemory(ctx, source, snapshot.Data())
	if err != nil {
		return nil, err
	}
	artifact := map[string]any{
		"schema": "per-lispai-stage-v1", "root_cid": string(s.cfg.Entity.Identity().RootCID),
		"expected_version": snapshot.Version, "source": source,
		"evaluation": result, "activation": "not_activated",
	}
	payload, err := json.Marshal(artifact)
	if err != nil {
		return nil, err
	}
	cid, err := s.cfg.Store.PutBlock(ctx, payload)
	if err != nil {
		return nil, err
	}
	if err := s.cfg.Store.Pin(ctx, cid); err != nil {
		return nil, err
	}
	return map[string]any{
		"stage_cid": cid, "activation": "not_activated",
		"expected_version": snapshot.Version, "committed": false, "result": result,
	}, nil
}

func (s *Server) handleLispStage(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	source, ok := decodeLisp(w, r)
	if !ok {
		return
	}
	result, err := s.stageLisp(r.Context(), source)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	writeJSON(w, result)
}

type lispProposalOperation struct {
	Proposals []per.LispProposal
}

func (op lispProposalOperation) Apply(state *per.MutableState) error {
	if len(op.Proposals) == 0 {
		return per.ErrInvalidProposal
	}
	for _, proposal := range op.Proposals {
		switch proposal.Kind {
		case per.LispProposalRemember:
			state.Set(proposal.Key, proposal.Value)
		case per.LispProposalDelete:
			state.Delete(proposal.Key)
		default:
			return per.ErrInvalidProposal
		}
	}
	return nil
}

func newTransitionID() (string, error) {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	return "per-admin-" + hex.EncodeToString(random), nil
}

func (s *Server) commitLisp(ctx context.Context, source string, expectedVersion uint64, transitionID string) (map[string]any, error) {
	snapshot := s.cfg.Entity.Snapshot()
	if snapshot.Version != expectedVersion {
		return nil, per.ErrStaleVersion
	}
	result, err := evaluateLispWithMemory(ctx, source, snapshot.Data())
	if err != nil {
		return nil, err
	}
	if len(result.Proposals) == 0 {
		return nil, fmt.Errorf("LispAI produced no state proposals to commit")
	}
	if strings.TrimSpace(transitionID) == "" {
		transitionID, err = newTransitionID()
		if err != nil {
			return nil, err
		}
	}
	evidence, err := s.cfg.Entity.RequestTransition(ctx, per.TransitionRequest{
		ID: transitionID, ActorID: s.cfg.ActorID, Capability: "lispai:mutate",
		ExpectedVersion: expectedVersion, Operation: lispProposalOperation{Proposals: result.Proposals},
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"transition_id": transitionID, "root_cid": string(s.cfg.Entity.Identity().RootCID),
		"version": evidence.ToVersion, "evidence_hash": evidence.Hash,
		"proposals": result.Proposals, "committed": true,
	}, nil
}

func (s *Server) handleLispCommit(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var input struct {
		Source          string  `json:"source"`
		ExpectedVersion *uint64 `json:"expected_version"`
		TransitionID    string  `json:"transition_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input); err != nil || input.ExpectedVersion == nil {
		http.Error(w, "invalid JSON or expected_version is missing", http.StatusBadRequest)
		return
	}
	result, err := s.commitLisp(r.Context(), input.Source, *input.ExpectedVersion, input.TransitionID)
	if err != nil {
		status := http.StatusUnprocessableEntity
		if err == per.ErrStaleVersion {
			status = http.StatusConflict
		}
		http.Error(w, err.Error(), status)
		return
	}
	writeJSON(w, result)
}

func (s *Server) stageAOS(ctx context.Context, source, root string) (map[string]any, error) {
	if per.RootCID(strings.TrimSpace(root)) != s.cfg.Entity.Identity().RootCID {
		return nil, per.ErrUnauthorized
	}
	manifest, err := per.CompileLISPAIAOS(source, s.cfg.Entity.Identity().RootCID)
	if err != nil {
		return nil, err
	}
	payload, err := manifest.CanonicalBytes()
	if err != nil {
		return nil, err
	}
	cid, err := s.cfg.Store.PutBlock(ctx, payload)
	if err != nil {
		return nil, err
	}
	if err := s.cfg.Store.Pin(ctx, cid); err != nil {
		return nil, err
	}
	definitionCID, err := manifest.DefinitionCID()
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"stage_cid": cid, "definition_cid": definitionCID,
		"activation": "not_activated", "committed": false,
		"name": manifest.Name, "version": manifest.Version,
	}, nil
}

func (s *Server) handleAOSStage(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var input struct {
		Source  string `json:"source"`
		RootCID string `json:"root_cid"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input); err != nil {
		http.Error(w, "invalid JSON or source too large", http.StatusBadRequest)
		return
	}
	result, err := s.stageAOS(r.Context(), input.Source, input.RootCID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	writeJSON(w, result)
}

type aosActivationOperation struct {
	Name          string
	Version       string
	DefinitionCID string
	AssemblyCID   string
}

func (op aosActivationOperation) Apply(state *per.MutableState) error {
	state.Set("node.aos.name", op.Name)
	state.Set("node.aos.version", op.Version)
	state.Set("node.aos.definition_cid", op.DefinitionCID)
	state.Set("node.aos.assembly_cid", op.AssemblyCID)
	return nil
}

func (s *Server) activateAOS(ctx context.Context, source string, expectedVersion uint64, transitionID string) (map[string]any, error) {
	rootCID := s.cfg.Entity.Identity().RootCID
	manifest, err := per.CompileLISPAIAOS(source, rootCID)
	if err != nil {
		return nil, err
	}
	assembly, err := per.AssembleAOSManifest(manifest)
	if err != nil {
		return nil, err
	}
	definitionCID, err := manifest.DefinitionCID()
	if err != nil {
		return nil, err
	}
	if s.cfg.Entity.Snapshot().Version != expectedVersion {
		return nil, per.ErrStaleVersion
	}
	if strings.TrimSpace(transitionID) == "" {
		transitionID, err = newTransitionID()
		if err != nil {
			return nil, err
		}
	}
	evidence, err := s.cfg.Entity.RequestTransition(ctx, per.TransitionRequest{
		ID: transitionID, ActorID: s.cfg.ActorID, Capability: "aos:define",
		ExpectedVersion: expectedVersion,
		Operation: aosActivationOperation{
			Name: manifest.Name, Version: manifest.Version,
			DefinitionCID: definitionCID, AssemblyCID: assembly.AssemblyCID,
		},
		AOSDefinition: &manifest,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"transition_id": transitionID, "root_cid": string(rootCID),
		"version": evidence.ToVersion, "evidence_hash": evidence.Hash,
		"definition_cid": definitionCID, "assembly_cid": assembly.AssemblyCID,
		"committed": true,
	}, nil
}

func (s *Server) handleAOSActivate(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var input struct {
		Source          string  `json:"source"`
		ExpectedVersion *uint64 `json:"expected_version"`
		TransitionID    string  `json:"transition_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&input); err != nil || input.ExpectedVersion == nil {
		http.Error(w, "invalid JSON or expected_version is missing", http.StatusBadRequest)
		return
	}
	result, err := s.activateAOS(r.Context(), input.Source, *input.ExpectedVersion, input.TransitionID)
	if err != nil {
		status := http.StatusUnprocessableEntity
		if err == per.ErrStaleVersion {
			status = http.StatusConflict
		}
		http.Error(w, err.Error(), status)
		return
	}
	writeJSON(w, result)
}

func (s *Server) handleAOSActive(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	cid := s.cfg.Entity.AOSDefinitionCID()
	if cid == "" {
		writeJSON(w, map[string]any{"active": false})
		return
	}
	block, err := s.cfg.Store.GetAOSDefinitionBlock(r.Context(), cid)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{
		"active": true, "definition_cid": cid,
		"effective_entity_version": block.EffectiveEntityVersion,
		"manifest":                 block.Manifest,
	})
}

func (s *Server) MCPHandler(next http.Handler, base MCPServer) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp" {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "MCP endpoint supports POST; server-initiated streams are not enabled", http.StatusMethodNotAllowed)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
				http.Error(w, "origin forbidden", http.StatusForbidden)
				return
			}
			if s.cfg.AllowedOrigin != "" {
				if origin != s.cfg.AllowedOrigin {
					http.Error(w, "origin forbidden", http.StatusForbidden)
					return
				}
			} else if !strings.EqualFold(u.Host, r.Host) {
				http.Error(w, "origin forbidden", http.StatusForbidden)
				return
			}
		}
		if !bearerMatches(r, s.cfg.MCPToken) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		accept := r.Header.Get("Accept")
		if !strings.Contains(accept, "application/json") || !strings.Contains(accept, "text/event-stream") {
			http.Error(w, "Accept must include application/json and text/event-stream", http.StatusNotAcceptable)
			return
		}
		if !strings.Contains(r.Header.Get("Content-Type"), "application/json") {
			http.Error(w, "content type must be application/json", http.StatusUnsupportedMediaType)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
		if err != nil {
			http.Error(w, "MCP message too large", http.StatusRequestEntityTooLarge)
			return
		}
		response, notification, err := s.dispatchMCP(r.Context(), body, base)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if notification {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(response)
	})
}
