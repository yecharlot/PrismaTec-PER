package nodeadmin

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	host "github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

type routingStatus interface { RoutingTableSize() int }

type Config struct {
	Host host.Host
	Router routingStatus
	Store *per.IPFSStore
	DataDir string
	StorageMode string
	DHTStorageMode string
	AdminToken string
	MCPToken string
	AllowedOrigin string
	StartedAt time.Time
}

type Server struct {
	cfg Config
}

func New(cfg Config) (*Server, error) {
	if cfg.Host == nil || cfg.Router == nil || cfg.Store == nil {
		return nil, fmt.Errorf("PER node admin requires host, DHT router and IPFS store")
	}
	if len(cfg.AdminToken) < 32 || len(cfg.MCPToken) < 32 {
		return nil, fmt.Errorf("PER admin and MCP tokens must each contain at least 32 characters")
	}
	if cfg.StartedAt.IsZero() { cfg.StartedAt = time.Now().UTC() }
	return &Server{cfg: cfg}, nil
}

func bearerMatches(r *http.Request, expected string) bool {
	value := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(value, "Bearer ") { return false }
	provided := strings.TrimSpace(strings.TrimPrefix(value, "Bearer "))
	return len(provided) == len(expected) && subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1
}

func (s *Server) adminAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !bearerMatches(r, s.cfg.AdminToken) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized); return
		}
		next.ServeHTTP(w,r)
	})
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter,r *http.Request) {
		if r.URL.Path != "/" { http.NotFound(w,r); return }
		w.Header().Set("Content-Type","text/html; charset=utf-8")
		w.Header().Set("Cache-Control","no-store")
		_,_ = w.Write([]byte(dashboardHTML))
	})
	api := http.NewServeMux()
	api.HandleFunc("/api/v1/status", s.handleStatus)
	api.HandleFunc("/api/v1/peers", s.handlePeers)
	api.HandleFunc("/api/v1/peers/disconnect", s.handleDisconnectPeer)
	api.HandleFunc("/api/v1/lispai/evaluate", s.handleLispEvaluate)
	api.HandleFunc("/api/v1/lispai/stage", s.handleLispStage)
	api.HandleFunc("/api/v1/aos/stage", s.handleAOSStage)
	mux.Handle("/api/", s.adminAuth(api))
	return mux
}

type statusResponse struct {
	Status string `json:"status"`
	PeerID string `json:"peer_id"`
	Addresses []string `json:"addresses"`
	ConnectedPeers int `json:"connected_peers"`
	RoutingTablePeers int `json:"routing_table_peers"`
	StorageMode string `json:"storage_mode"`
	DHTStorageMode string `json:"dht_storage_mode"`
	DataDir string `json:"data_dir"`
	UptimeSeconds int64 `json:"uptime_seconds"`
}

func (s *Server) status() statusResponse {
	addresses:=make([]string,0,len(s.cfg.Host.Addrs()))
	for _,a:=range s.cfg.Host.Addrs(){ addresses=append(addresses,a.String()) }
	return statusResponse{Status:"running",PeerID:s.cfg.Host.ID().String(),Addresses:addresses,
		ConnectedPeers:len(s.cfg.Host.Network().Peers()),RoutingTablePeers:s.cfg.Router.RoutingTableSize(),
		StorageMode:s.cfg.StorageMode,DHTStorageMode:s.cfg.DHTStorageMode,DataDir:s.cfg.DataDir,
		UptimeSeconds:int64(time.Since(s.cfg.StartedAt).Seconds())}
}
func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type","application/json")
	w.Header().Set("Cache-Control","no-store")
	_ = json.NewEncoder(w).Encode(value)
}
func method(w http.ResponseWriter,r *http.Request,want string) bool {
	if r.Method!=want { w.Header().Set("Allow",want); http.Error(w,"method not allowed",http.StatusMethodNotAllowed); return false }; return true
}
func (s *Server) handleStatus(w http.ResponseWriter,r *http.Request) {
	if !method(w,r,http.MethodGet){return}; writeJSON(w,s.status())
}
func (s *Server) handlePeers(w http.ResponseWriter,r *http.Request) {
	if !method(w,r,http.MethodGet){return}
	peers:=s.cfg.Host.Network().Peers()
	out:=make([]map[string]string,0,len(peers))
	for _,id:=range peers { info:=s.cfg.Host.Peerstore().PeerInfo(id); out=append(out,map[string]string{"peer_id":id.String(),"addresses":peer.AddrInfo{ID:id,Addrs:info.Addrs}.String()}) }
	writeJSON(w,map[string]any{"peers":out})
}
func (s *Server) handleDisconnectPeer(w http.ResponseWriter,r *http.Request) {
	if !method(w,r,http.MethodPost){return}
	var input struct{ PeerID string `json:"peer_id"` }
	if err:=json.NewDecoder(http.MaxBytesReader(w,r.Body,4096)).Decode(&input); err!=nil { http.Error(w,"invalid JSON",http.StatusBadRequest);return }
	id,err:=peer.Decode(strings.TrimSpace(input.PeerID)); if err!=nil { http.Error(w,"invalid peer_id",http.StatusBadRequest);return }
	if err:=s.cfg.Host.Network().ClosePeer(r.Context(),id); err!=nil { http.Error(w,err.Error(),http.StatusConflict);return }
	writeJSON(w,map[string]any{"disconnected":id.String()})
}

type lispInput struct { Source string `json:"source"` }
type lispResult struct { Value string `json:"value"`; Proposals []per.LispProposal `json:"proposals"` }
func evaluateLisp(ctx context.Context, source string) (lispResult,error) {
	if strings.TrimSpace(source)=="" { return lispResult{},fmt.Errorf("LispAI source is required") }
	form,err:=per.ParseLispValue(source,per.DefaultLispParseOptions()); if err!=nil{return lispResult{},err}
	evaluation,err:=per.EvaluateLisp(ctx,form,per.NewLispEnvironment(nil),per.DefaultLispEvalOptions()); if err!=nil{return lispResult{},err}
	value,err:=per.FormatLispValue(evaluation.Value); if err!=nil{return lispResult{},err}
	return lispResult{Value:value,Proposals:evaluation.Proposals},nil
}
func (s *Server) decodeLisp(w http.ResponseWriter,r *http.Request)(string,bool) {
	var input lispInput
	if err:=json.NewDecoder(http.MaxBytesReader(w,r.Body,1<<20)).Decode(&input);err!=nil {http.Error(w,"invalid JSON or source too large",http.StatusBadRequest);return "",false}
	return input.Source,true
}
func (s *Server) handleLispEvaluate(w http.ResponseWriter,r *http.Request) {
	if !method(w,r,http.MethodPost){return}; source,ok:=s.decodeLisp(w,r);if !ok{return}
	result,err:=evaluateLisp(r.Context(),source);if err!=nil{http.Error(w,err.Error(),http.StatusUnprocessableEntity);return}
	writeJSON(w,map[string]any{"mode":"dry_run","result":result,"committed":false})
}
func (s *Server) handleLispStage(w http.ResponseWriter,r *http.Request) {
	if !method(w,r,http.MethodPost){return}; source,ok:=s.decodeLisp(w,r);if !ok{return}
	result,err:=evaluateLisp(r.Context(),source);if err!=nil{http.Error(w,err.Error(),http.StatusUnprocessableEntity);return}
	artifact:=map[string]any{"schema":"per-lispai-stage-v1","source":source,"evaluation":result,"activation":"not_activated"}
	payload,err:=json.Marshal(artifact);if err!=nil{http.Error(w,"encode stage",http.StatusInternalServerError);return}
	cid,err:=s.cfg.Store.PutBlock(r.Context(),payload);if err!=nil{http.Error(w,"persist stage: "+err.Error(),http.StatusInternalServerError);return}
	if err:=s.cfg.Store.Pin(r.Context(),cid);err!=nil{http.Error(w,"pin stage: "+err.Error(),http.StatusInternalServerError);return}
	writeJSON(w,map[string]any{"stage_cid":cid,"activation":"not_activated","committed":false,"result":result})
}
func (s *Server) handleAOSStage(w http.ResponseWriter,r *http.Request) {
	if !method(w,r,http.MethodPost){return}
	var input struct{ Source string `json:"source"`; RootCID string `json:"root_cid"` }
	if err:=json.NewDecoder(http.MaxBytesReader(w,r.Body,1<<20)).Decode(&input);err!=nil{http.Error(w,"invalid JSON or source too large",http.StatusBadRequest);return}
	manifest,err:=per.CompileLISPAIAOS(input.Source,per.RootCID(strings.TrimSpace(input.RootCID)));if err!=nil{http.Error(w,err.Error(),http.StatusUnprocessableEntity);return}
	payload,err:=manifest.CanonicalBytes();if err!=nil{http.Error(w,err.Error(),http.StatusUnprocessableEntity);return}
	cid,err:=s.cfg.Store.PutBlock(r.Context(),payload);if err!=nil{http.Error(w,"persist AOS candidate: "+err.Error(),http.StatusInternalServerError);return}
	if err:=s.cfg.Store.Pin(r.Context(),cid);err!=nil{http.Error(w,"pin AOS candidate: "+err.Error(),http.StatusInternalServerError);return}
	definitionCID,err:=manifest.DefinitionCID();if err!=nil{http.Error(w,err.Error(),http.StatusUnprocessableEntity);return}
	writeJSON(w,map[string]any{"stage_cid":cid,"definition_cid":definitionCID,"activation":"not_activated","committed":false,"name":manifest.Name,"version":manifest.Version})
}

func (s *Server) MCPHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request) {
		if r.URL.Path!="/mcp" { next.ServeHTTP(w,r);return }
		if r.Method!=http.MethodPost { w.Header().Set("Allow","POST");http.Error(w,"MCP Streamable HTTP endpoint supports POST only",http.StatusMethodNotAllowed);return }
		if origin:=r.Header.Get("Origin");origin!="" {
			parsed,err:=net.LookupPort("tcp","80");_ = parsed
			_ = err
			uHost:=r.Host
			if s.cfg.AllowedOrigin!="" { if origin!=s.cfg.AllowedOrigin {http.Error(w,"origin forbidden",http.StatusForbidden);return} } else {
				originHost:=strings.TrimPrefix(strings.TrimPrefix(origin,"https://"),"http://")
				if strings.TrimSuffix(originHost,"/")!=uHost {http.Error(w,"origin forbidden",http.StatusForbidden);return}
			}
		}
		if !bearerMatches(r,s.cfg.MCPToken) {w.Header().Set("WWW-Authenticate","Bearer");http.Error(w,"unauthorized",http.StatusUnauthorized);return}
		if !strings.Contains(r.Header.Get("Content-Type"),"application/json") {http.Error(w,"content type must be application/json",http.StatusUnsupportedMediaType);return}
		body,err:=io.ReadAll(http.MaxBytesReader(w,r.Body,4<<20));if err!=nil{http.Error(w,"MCP message too large",http.StatusRequestEntityTooLarge);return}
		response,notification,err:=s.dispatchMCP(r.Context(),body)
		if err!=nil{http.Error(w,err.Error(),http.StatusBadRequest);return}
		if notification {w.WriteHeader(http.StatusAccepted);return}
		w.Header().Set("Content-Type","application/json");w.Header().Set("Cache-Control","no-store")
		_,_=w.Write(response)
	})
}

var _ = os.ErrNotExist
