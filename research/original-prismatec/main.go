// main.go - Nodo Local
package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	mathrand "math/rand"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ipfs/go-cid"
	"github.com/ipfs/go-datastore"
	"github.com/multiformats/go-multihash"

	ds_sync "github.com/ipfs/go-datastore/sync"
	"github.com/libp2p/go-libp2p"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	pubsub "github.com/libp2p/go-libp2p-pubsub"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/discovery/mdns"
	"github.com/multiformats/go-multiaddr"

	"golang.org/x/crypto/bcrypt"
)

// =============================================================================
// CONSTANTES
// =============================================================================

const AlsetProtocolID = "/ptec-an/sync/1.0.0"
const AlsetDataExchangeID = "/ptec-an/data/1.0.0"
const AlsetGossipTopic = "ptec-an-v4.0"
const BlocksDir = "blocks"
const StaticDir = "static"

const (
	NeuralSpikeTopic       = "ptec-an-neural-spike"
	InferenceRequestTopic  = "ptec-an-inference-request"
	InferenceResponseTopic = "ptec-an-inference-response"
	SynapticUpdateTopic    = "ptec-an-synaptic-update"
	MemoryQueryTopic       = "ptec-an-memory-query"
	MemoryResponseTopic    = "ptec-an-memory-response"
	NeuralStateSyncTopic   = "ptec-an-neural-sync"
	MemoryDistributedTopic = "ptec-an-memory-distributed"
)

// =============================================================================
// GITHUB PERSISTENCE
// =============================================================================

type GitHubPersistence struct {
	Owner     string
	Repo      string
	Path      string
	Token     string
	Branch    string
	commitSHA string
	mu        sync.Mutex
}

func NewGitHubPersistence(owner, repo, path, token string) *GitHubPersistence {
	return &GitHubPersistence{
		Owner:  owner,
		Repo:   repo,
		Path:   path,
		Token:  token,
		Branch: "main",
	}
}

func (g *GitHubPersistence) Save(data []byte, filename string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	content := base64.StdEncoding.EncodeToString(data)
	existingSHA, _ := g.getFileSHA(filename)

	url := fmt.Sprintf("https://api.github.com/repos/%s/%s/contents/%s/%s", g.Owner, g.Repo, g.Path, filename)

	payload := map[string]interface{}{
		"message": fmt.Sprintf("Update %s at %s", filename, time.Now().Format(time.RFC3339)),
		"content": content,
		"branch":  g.Branch,
	}

	if existingSHA != "" {
		payload["sha"] = existingSHA
	}

	jsonPayload, _ := json.Marshal(payload)

	req, err := http.NewRequest("PUT", url, bytes.NewBuffer(jsonPayload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "token "+g.Token)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 && resp.StatusCode != 201 {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("GitHub API error %d: %s", resp.StatusCode, string(body))
	}

	var result map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&result)

	if content, ok := result["content"].(map[string]interface{}); ok {
		if sha, ok := content["sha"].(string); ok {
			g.commitSHA = sha
			return sha, nil
		}
	}

	return "", nil
}

func (g *GitHubPersistence) Load(filename string) ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	url := fmt.Sprintf("https://api.github.com/repos/%s/%s/contents/%s/%s", g.Owner, g.Repo, g.Path, filename)

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "token "+g.Token)
	req.Header.Set("Accept", "application/vnd.github.v3+json")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == 404 {
		return nil, nil
	}

	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("GitHub API error %d: %s", resp.StatusCode, string(body))
	}

	var result map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&result)

	if content, ok := result["content"].(string); ok {
		decoded, err := base64.StdEncoding.DecodeString(content)
		if err != nil {
			return nil, err
		}
		return decoded, nil
	}

	return nil, fmt.Errorf("no content found")
}

func (g *GitHubPersistence) getFileSHA(filename string) (string, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/%s/contents/%s/%s", g.Owner, g.Repo, g.Path, filename)

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "token "+g.Token)
	req.Header.Set("Accept", "application/vnd.github.v3+json")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode == 404 {
		return "", nil
	}

	if resp.StatusCode != 200 {
		return "", fmt.Errorf("error getting file SHA")
	}

	var result map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&result)

	if sha, ok := result["sha"].(string); ok {
		return sha, nil
	}

	return "", nil
}

// =============================================================================
// ESTRUCTURAS BASE
// =============================================================================

type Agente struct {
	ID           string  `json:"id"`
	RootCID      string  `json:"root_cid"`
	UltimaActual int64   `json:"ultima_actualizacion"`
	BalanceUTXO  float64 `json:"balance_utxo"`
}

type NodoConfig struct {
	AdminPassHash string `json:"admin_pass_hash"`
	LastUpdate    int64  `json:"last_update"`
	Version       string `json:"version"`
}

type BlockInfo struct {
	CID     string `json:"cid"`
	Size    int    `json:"size"`
	Preview string `json:"preview"`
}

type PoHEvent struct {
	Timestamp   int64  `json:"timestamp"`
	EventType   string `json:"event_type"`
	Metadata    string `json:"metadata"`
	Signature   string `json:"signature,omitempty"`
	HumanitySig string `json:"humanity_sig"`
}

type HumanityProof struct {
	SessionID string     `json:"session_id"`
	Events    []PoHEvent `json:"events"`
	FinalSig  string     `json:"final_signature"`
}

var globalPoH = struct {
	sync.Mutex
	sessionID string
	events    []PoHEvent
}{
	sessionID: "",
	events:    []PoHEvent{},
}

type SynapticWeight struct {
	TargetNeuronID  string  `json:"target_neuron_id"`
	Weight          float64 `json:"weight"`
	LastUpdated     int64   `json:"last_updated"`
	SuccessfulFires int64   `json:"successful_fires"`
}

type NeuralState struct {
	MembranePotential float64                   `json:"membrane_potential"`
	LastSpikeTime     int64                     `json:"last_spike_time"`
	SpikeThreshold    float64                   `json:"spike_threshold"`
	LeakRate          float64                   `json:"leak_rate"`
	RefractoryPeriod  int64                     `json:"refractory_period"`
	Synapses          map[string]SynapticWeight `json:"synapses"`
	NeuronType        string                    `json:"neuron_type"`
}

type InferenceRequest struct {
	RequestID    string    `json:"request_id"`
	InputData    []float64 `json:"input_data"`
	OriginNodeID string    `json:"origin_node_id"`
	TTL          int       `json:"ttl"`
}

type InferenceResponse struct {
	RequestID      string    `json:"request_id"`
	OutputData     []float64 `json:"output_data"`
	ProcessingNode string    `json:"processing_node"`
	ProcessingTime int64     `json:"processing_time"`
}

type MemoryQuery struct {
	QueryID    string `json:"query_id"`
	Content    string `json:"content"`
	OriginNode string `json:"origin_node"`
	TTL        int    `json:"ttl"`
}

type MemoryResponse struct {
	QueryID       string   `json:"query_id"`
	Results       []string `json:"results"`
	Contents      []string `json:"contents"`
	ResponderNode string   `json:"responder_node"`
}

// =============================================================================
// EXTENSIONES: MÓDULOS, ENTIDADES, SEGURIDAD
// =============================================================================

type Modulo struct {
	ID         string                 `json:"id"`
	Nombre     string                 `json:"nombre"`
	Rol        string                 `json:"rol"`
	Atributos  map[string]interface{} `json:"atributos"`
	Relaciones []string               `json:"relaciones"`
	RootCID    string                 `json:"root_cid"`
	Owner      string                 `json:"owner"`
	CreatedAt  int64                  `json:"created_at"`
}

type EntidadProgramatica struct {
	ID        string                 `json:"id"`
	Tipo      string                 `json:"tipo"`
	Atributos map[string]interface{} `json:"atributos"`
	HeredaDe  string                 `json:"hereda_de"`
	ModuloID  string                 `json:"modulo_id"`
}

type RelacionEntidad struct {
	ID           string `json:"id"`
	EntidadA     string `json:"entidad_a"`
	EntidadB     string `json:"entidad_b"`
	Tipo         string `json:"tipo"`
	Cardinalidad string `json:"cardinalidad"`
}

type TokenAlset struct {
	Token     string   `json:"token"`
	AgentID   string   `json:"agent_id"`
	RootCID   string   `json:"root_cid"`
	ExpiresAt int64    `json:"expires_at"`
	Roles     []string `json:"roles"`
	Permisos  []string `json:"permisos"`
	Signature string   `json:"signature"`
}

type UsuarioRoles struct {
	AgentID string   `json:"agent_id"`
	Roles   []string `json:"roles"`
	Modulos []string `json:"modulos"`
}

var (
	modulosGlobales    = make(map[string]*Modulo)
	entidadesGlobales  = make(map[string]*EntidadProgramatica)
	relacionesGlobales = make(map[string]*RelacionEntidad)
	tokensActivos      = make(map[string]*TokenAlset)
	rolesGlobales      = make(map[string][]string)
	muModulos          sync.RWMutex
	muEntidades        sync.RWMutex
	muTokens           sync.RWMutex
)

// =============================================================================
// SISTEMA DE PULSOS (SSE)
// =============================================================================

type SSESubscriber struct {
	ch     chan string
	ctx    context.Context
	cancel context.CancelFunc
}

type PulseClient struct {
	url       string
	ctx       context.Context
	cancel    context.CancelFunc
	connected bool
	lastEvent time.Time
	reconnect chan bool
}

// =============================================================================
// TIPOS LISP
// =============================================================================

type LispValue interface{}

type LispSymbol string

type LispList []LispValue

type LispFunction func(args []LispValue, env *LispEnvironment) LispValue

type LispMacro func(args []LispValue, env *LispEnvironment) LispValue

type LispUserFunction struct {
	Params     []LispSymbol
	Body       []LispValue
	Env        *LispEnvironment
	IsVariadic bool
	RestParam  *LispSymbol
	OptParams  map[LispSymbol]LispValue
}

type LispEnvironment struct {
	parent    *LispEnvironment
	values    map[LispSymbol]LispValue
	functions map[LispSymbol]LispValue
}

func NewLispEnvironment(parent *LispEnvironment) *LispEnvironment {
	return &LispEnvironment{
		parent:    parent,
		values:    make(map[LispSymbol]LispValue),
		functions: make(map[LispSymbol]LispValue),
	}
}

func (e *LispEnvironment) Lookup(sym LispSymbol) (LispValue, bool) {
	if val, ok := e.values[sym]; ok {
		return val, true
	}
	if e.parent != nil {
		return e.parent.Lookup(sym)
	}
	return nil, false
}

func (e *LispEnvironment) LookupFunction(sym LispSymbol) (LispValue, bool) {
	if val, ok := e.functions[sym]; ok {
		return val, true
	}
	if e.parent != nil {
		return e.parent.LookupFunction(sym)
	}
	return nil, false
}

func (e *LispEnvironment) Set(sym LispSymbol, val LispValue) {
	e.values[sym] = val
}

func (e *LispEnvironment) SetFunction(sym LispSymbol, val LispValue) {
	e.functions[sym] = val
}

// =============================================================================
// PARSER LISP
// =============================================================================

type LispParser struct {
	tokens []string
	pos    int
}

func NewLispParser(input string) *LispParser {
	return &LispParser{
		tokens: tokenizeLisp(input),
		pos:    0,
	}
}

func tokenizeLisp(s string) []string {
	var tokens []string
	var current strings.Builder
	i := 0
	n := len(s)

	for i < n {
		r := rune(s[i])

		if r == ';' {
			for i < n && s[i] != '\n' {
				i++
			}
			continue
		}

		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			if current.Len() > 0 {
				tokens = append(tokens, current.String())
				current.Reset()
			}
			i++
			continue
		}

		if r == '"' {
			current.WriteRune(r)
			i++
			for i < n && (s[i] != '"' || (i > 0 && s[i-1] == '\\')) {
				current.WriteRune(rune(s[i]))
				i++
			}
			if i < n {
				current.WriteRune('"')
				i++
			}
			tokens = append(tokens, current.String())
			current.Reset()
			continue
		}

		if r == '`' {
			if current.Len() > 0 {
				tokens = append(tokens, current.String())
				current.Reset()
			}
			tokens = append(tokens, "`")
			i++
			continue
		}

		if r == ',' {
			if current.Len() > 0 {
				tokens = append(tokens, current.String())
				current.Reset()
			}
			if i+1 < n && s[i+1] == '@' {
				tokens = append(tokens, ",@")
				i += 2
			} else {
				tokens = append(tokens, ",")
				i++
			}
			continue
		}

		if r == '(' || r == ')' {
			if current.Len() > 0 {
				tokens = append(tokens, current.String())
				current.Reset()
			}
			tokens = append(tokens, string(r))
			i++
			continue
		}

		current.WriteRune(r)
		i++
	}

	if current.Len() > 0 {
		tokens = append(tokens, current.String())
	}

	return tokens
}

func (p *LispParser) Peek() string {
	if p.pos >= len(p.tokens) {
		return ""
	}
	return p.tokens[p.pos]
}

func (p *LispParser) Next() string {
	if p.pos >= len(p.tokens) {
		return ""
	}
	tok := p.tokens[p.pos]
	p.pos++
	return tok
}

func (p *LispParser) Parse() (LispValue, error) {
	tok := p.Peek()
	if tok == "" {
		return nil, fmt.Errorf("unexpected EOF")
	}

	switch tok {
	case "(":
		p.Next()
		return p.parseList()
	case "'":
		p.Next()
		expr, err := p.Parse()
		if err != nil {
			return nil, err
		}
		return LispList{LispSymbol("quote"), expr}, nil
	case "`":
		p.Next()
		expr, err := p.Parse()
		if err != nil {
			return nil, err
		}
		return LispList{LispSymbol("quasiquote"), expr}, nil
	case ",":
		p.Next()
		expr, err := p.Parse()
		if err != nil {
			return nil, err
		}
		return LispList{LispSymbol("unquote"), expr}, nil
	case ",@":
		p.Next()
		expr, err := p.Parse()
		if err != nil {
			return nil, err
		}
		return LispList{LispSymbol("unquote-splicing"), expr}, nil
	}

	p.Next()
	return p.parseAtom(tok)
}

func (p *LispParser) parseList() (LispValue, error) {
	list := LispList{}
	for p.Peek() != "" && p.Peek() != ")" {
		expr, err := p.Parse()
		if err != nil {
			return nil, err
		}
		list = append(list, expr)
	}
	if p.Peek() != ")" {
		return nil, fmt.Errorf("missing closing parenthesis")
	}
	p.Next()
	return list, nil
}

func (p *LispParser) parseAtom(tok string) (LispValue, error) {
	if val, err := strconv.ParseFloat(tok, 64); err == nil {
		return val, nil
	}
	if val, err := strconv.ParseInt(tok, 10, 64); err == nil {
		return float64(val), nil
	}
	if tok == "t" || tok == "T" {
		return true, nil
	}
	if tok == "nil" || tok == "NIL" || tok == "null" {
		return nil, nil
	}
	if strings.HasPrefix(tok, "\"") && strings.HasSuffix(tok, "\"") {
		return strings.Trim(tok, "\""), nil
	}
	return LispSymbol(tok), nil
}

// =============================================================================
// EVALUADOR LISP
// =============================================================================

type LispEvaluator struct {
	globalEnv *LispEnvironment
	nodo      *NodoAlset
	mu        sync.RWMutex
}

func NewLispEvaluator(nodo *NodoAlset) *LispEvaluator {
	eval := &LispEvaluator{
		globalEnv: NewLispEnvironment(nil),
		nodo:      nodo,
	}
	eval.initBuiltins()
	return eval
}

func (e *LispEvaluator) expandQuasiquote(expr LispValue, env *LispEnvironment) LispValue {
	switch v := expr.(type) {
	case LispList:
		if len(v) > 0 {
			if first, ok := v[0].(LispSymbol); ok {
				switch first {
				case "unquote":
					if len(v) == 2 {
						return e.evalInternal(v[1], env)
					}
				case "quasiquote":
					if len(v) == 2 {
						return e.expandQuasiquote(v[1], env)
					}
				}
			}
		}
		result := make(LispList, len(v))
		for i, item := range v {
			result[i] = e.expandQuasiquote(item, env)
		}
		return result
	default:
		return v
	}
}

func (e *LispEvaluator) macroexpand1(form LispValue, env *LispEnvironment) LispValue {
	if list, ok := form.(LispList); ok && len(list) > 0 {
		if sym, ok := list[0].(LispSymbol); ok {
			if macro, ok := env.LookupFunction(sym); ok {
				if macroFunc, ok := macro.(LispMacro); ok {
					return macroFunc(list[1:], env)
				}
			}
		}
	}
	return form
}

func (e *LispEvaluator) macroexpand(form LispValue, env *LispEnvironment) LispValue {
	expanded := e.macroexpand1(form, env)
	if expanded == form {
		return expanded
	}
	return e.macroexpand(expanded, env)
}

func (e *LispEvaluator) expandMacros(expr LispValue, env *LispEnvironment) LispValue {
	list, ok := expr.(LispList)
	if !ok || len(list) == 0 {
		return expr
	}

	first, ok := list[0].(LispSymbol)
	if !ok {
		result := make(LispList, len(list))
		for i, item := range list {
			result[i] = e.expandMacros(item, env)
		}
		return result
	}

	specialForms := map[string]bool{
		"quote": true, "if": true, "progn": true, "let": true, "let*": true,
		"lambda": true, "defun": true, "defmacro": true, "setq": true,
		"cond": true, "and": true, "or": true,
	}

	if specialForms[string(first)] {
		result := make(LispList, len(list))
		result[0] = first
		for i := 1; i < len(list); i++ {
			result[i] = e.expandMacros(list[i], env)
		}
		return result
	}

	if macroValue, exists := env.functions[first]; exists {
		if macroFunc, isMacro := macroValue.(LispMacro); isMacro {
			expanded := macroFunc(list[1:], env)
			if expandedList, ok := expanded.(LispList); ok && len(expandedList) > 0 {
				if q, ok := expandedList[0].(LispSymbol); ok && q == "quasiquote" && len(expandedList) == 2 {
					return e.expandQuasiquote(expandedList[1], env)
				}
			}
			return e.expandMacros(expanded, env)
		}
	}

	result := make(LispList, len(list))
	result[0] = first
	for i := 1; i < len(list); i++ {
		result[i] = e.expandMacros(list[i], env)
	}
	return result
}

func (e *LispEvaluator) Eval(code string) (LispValue, error) {
	parser := NewLispParser(code)
	expr, err := parser.Parse()
	if err != nil {
		return nil, err
	}
	expanded := e.expandMacros(expr, e.globalEnv)
	return e.evalInternal(expanded, e.globalEnv), nil
}

func (e *LispEvaluator) ExpandDebug(code string) (LispValue, error) {
	parser := NewLispParser(code)
	expr, err := parser.Parse()
	if err != nil {
		return nil, err
	}
	fmt.Printf("Original: %#v\n", expr)
	expanded := e.expandMacros(expr, e.globalEnv)
	fmt.Printf("Expandido: %#v\n", expanded)
	return expanded, nil
}

// evalInternal es el método privado de evaluación
func (e *LispEvaluator) evalInternal(expr LispValue, env *LispEnvironment) LispValue {
	switch v := expr.(type) {
	case nil:
		return nil
	case bool:
		return v
	case float64:
		return v
	case string:
		return v
	case LispSymbol:
		if val, ok := env.Lookup(v); ok {
			return val
		}
		if val, ok := env.LookupFunction(v); ok {
			return val
		}
		return v
	case LispList:
		if len(v) == 0 {
			return LispList{}
		}
		first, ok := v[0].(LispSymbol)
		if !ok {
			return e.evalList(v, env)
		}
		switch first {
		case "quote":
			if len(v) >= 2 {
				return v[1]
			}
			return nil
		case "if":
			if len(v) < 3 {
				return nil
			}
			test := e.evalInternal(v[1], env)
			if isTruthy(test) {
				return e.evalInternal(v[2], env)
			}
			if len(v) >= 4 {
				return e.evalInternal(v[3], env)
			}
			return nil
		case "progn":
			var result LispValue = nil
			for i := 1; i < len(v); i++ {
				result = e.evalInternal(v[i], env)
			}
			return result
		case "let":
			return e.evalSpecialLet(v, env)
		case "let*":
			return e.evalSpecialLetStar(v, env)
		case "lambda":
			return e.evalSpecialLambda(v, env)
		case "defun":
			return e.evalSpecialDefun(v, env)
		case "defmacro":
			return e.evalSpecialDefmacro(v, env)
		case "quasiquote":
			if len(v) >= 2 {
				return e.expandQuasiquote(v[1], env)
			}
			return nil
		default:
			fn := e.evalInternal(v[0], env)
			args := make([]LispValue, len(v)-1)
			for i, arg := range v[1:] {
				args[i] = e.evalInternal(arg, env)
			}
			return e.apply(fn, args, env)
		}
	default:
		return expr
	}
}

func (e *LispEvaluator) evalList(list LispList, env *LispEnvironment) LispValue {
	result := make(LispList, len(list))
	for i, item := range list {
		result[i] = e.evalInternal(item, env)
	}
	return result
}

func (e *LispEvaluator) evalSpecialLet(list LispList, env *LispEnvironment) LispValue {
	if len(list) < 3 {
		return nil
	}
	bindings, ok := list[1].(LispList)
	if !ok {
		return nil
	}
	newEnv := NewLispEnvironment(env)
	for _, binding := range bindings {
		if pair, ok := binding.(LispList); ok && len(pair) >= 2 {
			if varName, ok := pair[0].(LispSymbol); ok {
				val := e.evalInternal(pair[1], env)
				newEnv.Set(varName, val)
			}
		}
	}
	var result LispValue = nil
	for i := 2; i < len(list); i++ {
		result = e.evalInternal(list[i], newEnv)
	}
	return result
}

func (e *LispEvaluator) evalSpecialLambda(list LispList, env *LispEnvironment) LispValue {
	if len(list) < 3 {
		return "error: lambda requiere parámetros y cuerpo"
	}
	paramsValue := list[1]
	body := list[2:]
	var params []LispSymbol
	if paramList, ok := paramsValue.(LispList); ok {
		for _, p := range paramList {
			if sym, ok := p.(LispSymbol); ok {
				params = append(params, sym)
			}
		}
	}
	return LispUserFunction{
		Params: params,
		Body:   body,
		Env:    env,
	}
}

func (e *LispEvaluator) evalSpecialDefmacro(list LispList, env *LispEnvironment) LispValue {
	if len(list) < 4 {
		return "error: defmacro requiere (nombre parámetros cuerpo)"
	}
	macroName, ok := list[1].(LispSymbol)
	if !ok {
		return "error: defmacro requiere símbolo como nombre"
	}
	var paramNames []LispSymbol
	hasRest := false
	restIndex := -1
	var restName LispSymbol
	if params, ok := list[2].(LispList); ok {
		for i, p := range params {
			if sym, ok := p.(LispSymbol); ok {
				s := string(sym)
				if s == "&rest" || s == "&body" {
					hasRest = true
					restIndex = i
					if i+1 < len(params) {
						if restSym, ok := params[i+1].(LispSymbol); ok {
							restName = restSym
						}
					}
					break
				}
				paramNames = append(paramNames, sym)
			}
		}
	}
	body := list[3:]
	macro := LispMacro(func(macroArgs []LispValue, macroEnv *LispEnvironment) LispValue {
		newEnv := NewLispEnvironment(macroEnv)
		if hasRest && restName != "" {
			for i := 0; i < restIndex; i++ {
				if i < len(macroArgs) {
					newEnv.Set(paramNames[i], macroArgs[i])
				} else {
					newEnv.Set(paramNames[i], nil)
				}
			}
			restArgs := make(LispList, 0)
			for i := restIndex; i < len(macroArgs); i++ {
				restArgs = append(restArgs, macroArgs[i])
			}
			newEnv.Set(restName, restArgs)
		} else {
			for i, p := range paramNames {
				if i < len(macroArgs) {
					newEnv.Set(p, macroArgs[i])
				} else {
					newEnv.Set(p, nil)
				}
			}
		}
		var expansion LispValue = nil
		for _, expr := range body {
			expansion = e.evalInternal(expr, newEnv)
		}
		return expansion
	})
	e.globalEnv.functions[macroName] = macro
	fmt.Printf("📦 Macro definida: %s\n", macroName)
	return macroName
}

func (e *LispEvaluator) evalSpecialDefun(list LispList, env *LispEnvironment) LispValue {
	if len(list) < 4 {
		return "error: defun requiere nombre, parámetros y cuerpo"
	}
	funcName, ok := list[1].(LispSymbol)
	if !ok {
		return "error: defun requiere un símbolo como nombre"
	}
	paramsValue := list[2]
	body := list[3:]
	var params []LispSymbol
	if paramList, ok := paramsValue.(LispList); ok {
		for _, p := range paramList {
			if sym, ok := p.(LispSymbol); ok {
				params = append(params, sym)
			}
		}
	}
	userFunc := LispUserFunction{
		Params: params,
		Body:   body,
		Env:    env,
	}
	env.SetFunction(funcName, userFunc)
	return funcName
}

func (e *LispEvaluator) evalSpecialLetStar(list LispList, env *LispEnvironment) LispValue {
	if len(list) < 3 {
		return nil
	}
	bindings, ok := list[1].(LispList)
	if !ok {
		return nil
	}
	newEnv := NewLispEnvironment(env)
	for _, binding := range bindings {
		if pair, ok := binding.(LispList); ok && len(pair) >= 2 {
			if varName, ok := pair[0].(LispSymbol); ok {
				val := e.evalInternal(pair[1], newEnv)
				newEnv.Set(varName, val)
			}
		}
	}
	var result LispValue = nil
	for i := 2; i < len(list); i++ {
		result = e.evalInternal(list[i], newEnv)
	}
	return result
}

func (e *LispEvaluator) apply(fn LispValue, args []LispValue, env *LispEnvironment) LispValue {
	switch f := fn.(type) {
	case LispFunction:
		return f(args, env)
	case LispUserFunction:
		newEnv := NewLispEnvironment(f.Env)
		for i, param := range f.Params {
			if i < len(args) {
				newEnv.Set(param, args[i])
			} else {
				newEnv.Set(param, nil)
			}
		}
		var result LispValue = nil
		for _, expr := range f.Body {
			result = e.evalInternal(expr, newEnv)
		}
		return result
	default:
		return fmt.Sprintf("error: %v no es una función", fn)
	}
}

// =============================================================================
// FUNCIONES AUXILIARES
// =============================================================================

func toFloat(v LispValue) float64 {
	switch val := v.(type) {
	case float64:
		return val
	case int:
		return float64(val)
	case string:
		if f, err := strconv.ParseFloat(val, 64); err == nil {
			return f
		}
		return 0
	default:
		return 0
	}
}

func isTruthy(v LispValue) bool {
	if v == nil {
		return false
	}
	if b, ok := v.(bool); ok {
		return b
	}
	if f, ok := v.(float64); ok {
		return f != 0
	}
	if s, ok := v.(string); ok {
		return s != ""
	}
	if _, ok := v.(LispList); ok {
		return true
	}
	return true
}

func equalValue(a, b LispValue) bool {
	return fmt.Sprintf("%v", a) == fmt.Sprintf("%v", b)
}

func generarUUID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func floatSliceToList(f []float64) LispList {
	result := make(LispList, len(f))
	for i, v := range f {
		result[i] = v
	}
	return result
}

// Convierte un valor decodificado de JSON a un LispValue apropiado
func convertToLispValue(v interface{}) LispValue {
	switch val := v.(type) {
	case []interface{}:
		result := make(LispList, len(val))
		for i, item := range val {
			result[i] = convertToLispValue(item)
		}
		return result
	case map[string]interface{}:
		m := make(map[LispSymbol]LispValue)
		for k, v2 := range val {
			m[LispSymbol(k)] = convertToLispValue(v2)
		}
		return m
	case string:
		return LispSymbol(val)
	case float64:
		return val
	case bool:
		return val
	case nil:
		return nil
	default:
		return v
	}
}

// Convierte una LispList a una representación S-expression con paréntesis
func lispListToString(list LispList) string {
	var sb strings.Builder
	sb.WriteString("(")
	for i, item := range list {
		if i > 0 {
			sb.WriteString(" ")
		}
		switch v := item.(type) {
		case LispList:
			sb.WriteString(lispListToString(v))
		case float64:
			sb.WriteString(strconv.FormatFloat(v, 'f', -1, 64))
		case string:
			sb.WriteString(strconv.Quote(v))
		case LispSymbol:
			sb.WriteString(string(v))
		default:
			sb.WriteString(fmt.Sprintf("%v", v))
		}
	}
	sb.WriteString(")")
	return sb.String()
}

func canonicalizeJSON(data interface{}) ([]byte, error) {
	buffer := &bytes.Buffer{}
	enc := json.NewEncoder(buffer)
	enc.SetEscapeHTML(false)
	if err := encodeCanonical(buffer, data); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func encodeCanonical(w *bytes.Buffer, v interface{}) error {
	switch val := v.(type) {
	case map[string]interface{}:
		w.WriteByte('{')
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for i, k := range keys {
			if i > 0 {
				w.WriteByte(',')
			}
			keyBytes, _ := json.Marshal(k)
			w.Write(keyBytes)
			w.WriteByte(':')
			if err := encodeCanonical(w, val[k]); err != nil {
				return err
			}
		}
		w.WriteByte('}')
	case []interface{}:
		w.WriteByte('[')
		for i, item := range val {
			if i > 0 {
				w.WriteByte(',')
			}
			if err := encodeCanonical(w, item); err != nil {
				return err
			}
		}
		w.WriteByte(']')
	case string:
		b, _ := json.Marshal(val)
		w.Write(b)
	case float64:
		w.WriteString(strconv.FormatFloat(val, 'f', -1, 64))
	case bool:
		if val {
			w.WriteString("true")
		} else {
			w.WriteString("false")
		}
	case nil:
		w.WriteString("null")
	default:
		b, err := json.Marshal(val)
		if err != nil {
			return err
		}
		w.Write(b)
	}
	return nil
}

func generarHTMLBase(agenteID string) string {
	return "<!DOCTYPE html><html><head><meta charset=\"UTF-8\"><title>" + agenteID + " - Alset App</title><style>*{margin:0;padding:0;box-sizing:border-box;}body{font-family:system-ui;background:#0A0A0A;color:#FFF;}.header{background:#141414;padding:1rem 2rem;border-bottom:2px solid #F4B400;}.container{padding:2rem;max-width:1200px;margin:0 auto;}.card{background:#141414;border-radius:12px;padding:1.5rem;margin-bottom:1.5rem;border:1px solid rgba(244,180,0,0.2);}button{background:#F4B400;border:none;padding:0.5rem 1rem;border-radius:8px;cursor:pointer;}</style></head><body><div class=\"header\"><h1>" + agenteID + "</h1></div><div class=\"container\" id=\"app\"><div class=\"card\"><h3>Bienvenido</h3><p>App generada por Alset</p></div></div></body></html>"
}

func generarHTMLParaPlantilla(nombre string, tipo string) string {
	return "<!DOCTYPE html><html><head><meta charset=\"UTF-8\"><title>" + nombre + " - Alset App</title><style>*{margin:0;padding:0;box-sizing:border-box;}body{font-family:system-ui;background:#0A0A0A;color:#FFF;}.header{background:#141414;padding:2rem;text-align:center;border-bottom:3px solid #F4B400;}.header h1{font-size:2rem;}.container{padding:2rem;max-width:1200px;margin:0 auto;}.card{background:#141414;border-radius:12px;padding:1.5rem;margin-bottom:1.5rem;border:1px solid rgba(244,180,0,0.2);}button{background:#F4B400;border:none;padding:0.5rem 1rem;border-radius:8px;cursor:pointer;}</style></head><body><div class=\"header\"><h1>" + nombre + "</h1><p>Tu app en Alset Network</p></div><div class=\"container\"><div class=\"card\"><h3>Bienvenido</h3><p>App tipo: " + tipo + "</p><button onclick=\"alert('App funcionando')\">Probar</button></div></div></body></html>"
}

// =============================================================================
// REGISTRO DE PRIMITIVAS NATIVAS (BUILTINS)
// =============================================================================

func (e *LispEvaluator) initBuiltins() {
	// === PRIMITIVAS ARITMÉTICAS Y LÓGICAS ===
	e.globalEnv.SetFunction("+", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		sum := 0.0
		for _, arg := range args {
			sum += toFloat(e.evalInternal(arg, env))
		}
		return sum
	}))

	e.globalEnv.SetFunction("-", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) == 0 {
			return 0.0
		}
		first := toFloat(e.evalInternal(args[0], env))
		if len(args) == 1 {
			return -first
		}
		result := first
		for i := 1; i < len(args); i++ {
			result -= toFloat(e.evalInternal(args[i], env))
		}
		return result
	}))

	e.globalEnv.SetFunction("*", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		result := 1.0
		for _, arg := range args {
			result *= toFloat(e.evalInternal(arg, env))
		}
		return result
	}))

	e.globalEnv.SetFunction("/", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) == 0 {
			return 1.0
		}
		first := toFloat(e.evalInternal(args[0], env))
		if len(args) == 1 {
			return 1.0 / first
		}
		result := first
		for i := 1; i < len(args); i++ {
			div := toFloat(e.evalInternal(args[i], env))
			if div != 0 {
				result /= div
			}
		}
		return result
	}))

	e.globalEnv.SetFunction("<", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return true
		}
		prev := toFloat(e.evalInternal(args[0], env))
		for i := 1; i < len(args); i++ {
			curr := toFloat(e.evalInternal(args[i], env))
			if prev >= curr {
				return false
			}
			prev = curr
		}
		return true
	}))

	e.globalEnv.SetFunction("<=", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return true
		}
		prev := toFloat(e.evalInternal(args[0], env))
		for i := 1; i < len(args); i++ {
			curr := toFloat(e.evalInternal(args[i], env))
			if prev > curr {
				return false
			}
			prev = curr
		}
		return true
	}))

	e.globalEnv.SetFunction(">", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return true
		}
		prev := toFloat(e.evalInternal(args[0], env))
		for i := 1; i < len(args); i++ {
			curr := toFloat(e.evalInternal(args[i], env))
			if prev <= curr {
				return false
			}
			prev = curr
		}
		return true
	}))

	e.globalEnv.SetFunction(">=", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return true
		}
		prev := toFloat(e.evalInternal(args[0], env))
		for i := 1; i < len(args); i++ {
			curr := toFloat(e.evalInternal(args[i], env))
			if prev < curr {
				return false
			}
			prev = curr
		}
		return true
	}))

	e.globalEnv.SetFunction("=", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return true
		}
		first := e.evalInternal(args[0], env)
		for i := 1; i < len(args); i++ {
			if !equalValue(first, e.evalInternal(args[i], env)) {
				return false
			}
		}
		return true
	}))

	e.globalEnv.SetFunction("and", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		for _, arg := range args {
			val := e.evalInternal(arg, env)
			if !isTruthy(val) {
				return false
			}
		}
		return true
	}))

	e.globalEnv.SetFunction("or", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		for _, arg := range args {
			val := e.evalInternal(arg, env)
			if isTruthy(val) {
				return true
			}
		}
		return false
	}))

	e.globalEnv.SetFunction("not", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) == 0 {
			return true
		}
		return !isTruthy(e.evalInternal(args[0], env))
	}))

	// === PRIMITIVAS DE LISTAS ===
	e.globalEnv.SetFunction("list", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		result := make(LispList, len(args))
		for i, arg := range args {
			result[i] = e.evalInternal(arg, env)
		}
		return result
	}))

	e.globalEnv.SetFunction("car", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) == 0 {
			return nil
		}
		list := e.evalInternal(args[0], env)
		if l, ok := list.(LispList); ok && len(l) > 0 {
			return l[0]
		}
		return nil
	}))

	e.globalEnv.SetFunction("cdr", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) == 0 {
			return LispList{}
		}
		list := e.evalInternal(args[0], env)
		if l, ok := list.(LispList); ok && len(l) > 1 {
			return l[1:]
		}
		return LispList{}
	}))

	e.globalEnv.SetFunction("cons", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return args
		}
		first := e.evalInternal(args[0], env)
		rest := e.evalInternal(args[1], env)
		if l, ok := rest.(LispList); ok {
			return append(LispList{first}, l...)
		}
		return LispList{first, rest}
	}))

	e.globalEnv.SetFunction("append", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		result := LispList{}
		for _, arg := range args {
			val := e.evalInternal(arg, env)
			if l, ok := val.(LispList); ok {
				result = append(result, l...)
			} else {
				result = append(result, val)
			}
		}
		return result
	}))

	e.globalEnv.SetFunction("length", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) == 0 {
			return 0.0
		}
		val := e.evalInternal(args[0], env)
		if l, ok := val.(LispList); ok {
			return float64(len(l))
		}
		return 1.0
	}))

	e.globalEnv.SetFunction("mapcar", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return nil
		}
		fn := args[0]
		lists := make([]LispList, len(args)-1)
		maxLen := 0
		for i := 1; i < len(args); i++ {
			lst, ok := args[i].(LispList)
			if !ok {
				return fmt.Sprintf("error: argumento %d no es una lista", i)
			}
			lists[i-1] = lst
			if len(lst) > maxLen {
				maxLen = len(lst)
			}
		}
		result := make(LispList, 0, maxLen)
		for i := 0; i < maxLen; i++ {
			callArgs := make([]LispValue, len(lists))
			for j, lst := range lists {
				if i < len(lst) {
					callArgs[j] = lst[i]
				} else {
					callArgs[j] = nil
				}
			}
			val := e.apply(fn, callArgs, env)
			result = append(result, val)
		}
		return result
	}))

	e.globalEnv.SetFunction("reduce", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return nil
		}
		fn := args[0]
		lst, ok := args[1].(LispList)
		if !ok {
			return nil
		}
		if len(lst) == 0 {
			return nil
		}
		result := lst[0]
		for i := 1; i < len(lst); i++ {
			result = e.apply(fn, []LispValue{result, lst[i]}, env)
		}
		return result
	}))

	e.globalEnv.SetFunction("remove-if-not", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return nil
		}
		fn := args[0]
		lst, ok := args[1].(LispList)
		if !ok {
			return nil
		}
		result := make(LispList, 0)
		for _, item := range lst {
			test := e.apply(fn, []LispValue{item}, env)
			if isTruthy(test) {
				result = append(result, item)
			}
		}
		return result
	}))

	e.globalEnv.SetFunction("every", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return true
		}
		fn := args[0]
		lst, ok := args[1].(LispList)
		if !ok {
			return false
		}
		for _, item := range lst {
			if !isTruthy(e.apply(fn, []LispValue{item}, env)) {
				return false
			}
		}
		return true
	}))

	e.globalEnv.SetFunction("some", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return false
		}
		fn := args[0]
		lst, ok := args[1].(LispList)
		if !ok {
			return false
		}
		for _, item := range lst {
			if isTruthy(e.apply(fn, []LispValue{item}, env)) {
				return true
			}
		}
		return false
	}))

	e.globalEnv.SetFunction("assoc", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return nil
		}
		key := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		lst, ok := e.evalInternal(args[1], env).(LispList)
		if !ok {
			return nil
		}
		for _, item := range lst {
			if pair, ok := item.(LispList); ok && len(pair) > 0 {
				if fmt.Sprintf("%v", pair[0]) == key {
					return pair
				}
			}
		}
		return nil
	}))

	e.globalEnv.SetFunction("cadr", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return nil
		}
		lst := e.evalInternal(args[0], env)
		if l, ok := lst.(LispList); ok && len(l) >= 2 {
			return l[1]
		}
		return nil
	}))

	e.globalEnv.SetFunction("caddr", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return nil
		}
		lst := e.evalInternal(args[0], env)
		if l, ok := lst.(LispList); ok && len(l) >= 3 {
			return l[2]
		}
		return nil
	}))

	e.globalEnv.SetFunction("cadddr", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return nil
		}
		lst := e.evalInternal(args[0], env)
		if l, ok := lst.(LispList); ok && len(l) >= 4 {
			return l[3]
		}
		return nil
	}))

	// === FUNCIONES MATEMÁTICAS ===
	mathFuncs := map[string]func(float64) float64{
		"sin": math.Sin, "cos": math.Cos, "tan": math.Tan,
		"asin": math.Asin, "acos": math.Acos, "atan": math.Atan,
		"sinh": math.Sinh, "cosh": math.Cosh, "tanh": math.Tanh,
		"exp": math.Exp, "sqrt": math.Sqrt, "abs": math.Abs,
		"floor": math.Floor, "round": math.Round,
	}
	for name, fn := range mathFuncs {
		f := fn
		e.globalEnv.SetFunction(LispSymbol(name), LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
			if len(args) == 0 {
				return 0.0
			}
			return f(toFloat(e.evalInternal(args[0], env)))
		}))
	}

	e.globalEnv.SetFunction("expt", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return 1.0
		}
		return math.Pow(toFloat(e.evalInternal(args[0], env)), toFloat(e.evalInternal(args[1], env)))
	}))

	// === FUNCIONES DE CADENAS Y IO ===
	e.globalEnv.SetFunction("concat", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		var result strings.Builder
		for _, arg := range args {
			val := e.evalInternal(arg, env)
			result.WriteString(fmt.Sprintf("%v", val))
		}
		return result.String()
	}))

	e.globalEnv.SetFunction("format", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return ""
		}
		formatStr := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		var printfArgs []interface{}
		for i := 1; i < len(args); i++ {
			printfArgs = append(printfArgs, e.evalInternal(args[i], env))
		}
		return fmt.Sprintf(formatStr, printfArgs...)
	}))

	e.globalEnv.SetFunction("log", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		msg := fmt.Sprintf("🤖 [LISPAI]: %v", e.evalInternal(args[0], env))
		fmt.Fprintln(os.Stdout, msg)
		return msg
	}))

	e.globalEnv.SetFunction("println", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		for _, arg := range args {
			fmt.Printf("%v ", e.evalInternal(arg, env))
		}
		fmt.Println()
		return nil
	}))

	e.globalEnv.SetFunction("current-time", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		return float64(time.Now().Unix())
	}))

	e.globalEnv.SetFunction("strcat", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		result := ""
		for _, arg := range args {
			result += fmt.Sprintf("%v", e.evalInternal(arg, env))
		}
		return result
	}))

	// === FUNCIONES DE CONTROL DE FLUJO ===
	e.globalEnv.SetFunction("quote", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) == 0 {
			return nil
		}
		return args[0]
	}))

	e.globalEnv.SetFunction("progn", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		var result LispValue = nil
		for _, arg := range args {
			result = e.evalInternal(arg, env)
		}
		return result
	}))

	e.globalEnv.SetFunction("setq", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return "error: setq requiere al menos 2 argumentos"
		}
		var result LispValue = nil
		for i := 0; i < len(args); i += 2 {
			if i+1 >= len(args) {
				break
			}
			if sym, ok := args[i].(LispSymbol); ok {
				val := e.evalInternal(args[i+1], env)
				env.Set(sym, val)
				result = val
			}
		}
		return result
	}))

	e.globalEnv.SetFunction("while", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return nil
		}
		var result LispValue = nil
		for {
			test := e.evalInternal(args[0], env)
			if !isTruthy(test) {
				break
			}
			for i := 1; i < len(args); i++ {
				result = e.evalInternal(args[i], env)
			}
		}
		return result
	}))

	e.globalEnv.SetFunction("dotimes", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return nil
		}
		binding, ok := args[0].(LispList)
		if !ok || len(binding) < 2 {
			return "error: dotimes requiere (variable n)"
		}
		varName, ok := binding[0].(LispSymbol)
		if !ok {
			return "error: dotimes requiere un símbolo como variable"
		}
		nVal := e.evalInternal(binding[1], env)
		n, ok := nVal.(float64)
		if !ok {
			return "error: dotimes requiere un número como límite"
		}
		body := args[1:]
		var result LispValue = nil
		for i := 0; i < int(n); i++ {
			env.Set(varName, float64(i))
			for _, expr := range body {
				result = e.evalInternal(expr, env)
			}
		}
		return result
	}))

	e.globalEnv.SetFunction("dolist", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return nil
		}
		binding, ok := args[0].(LispList)
		if !ok || len(binding) < 2 {
			return "error: dolist requiere (variable lista)"
		}
		varName, ok := binding[0].(LispSymbol)
		if !ok {
			return "error: dolist requiere un símbolo como variable"
		}
		listVal := e.evalInternal(binding[1], env)
		lst, ok := listVal.(LispList)
		if !ok {
			return "error: dolist requiere una lista para iterar"
		}
		body := args[1:]
		var result LispValue = nil
		for _, item := range lst {
			env.Set(varName, item)
			for _, expr := range body {
				result = e.evalInternal(expr, env)
			}
		}
		return result
	}))

	// === FUNCIONES LAMBDA Y DEFINICIONES ===
	e.globalEnv.SetFunction("lambda", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return "error: lambda requiere parámetros y cuerpo"
		}
		paramsValue := args[0]
		body := args[1:]
		var params []LispSymbol
		if paramList, ok := paramsValue.(LispList); ok {
			for _, p := range paramList {
				if sym, ok := p.(LispSymbol); ok {
					params = append(params, sym)
				}
			}
		}
		return LispUserFunction{
			Params: params,
			Body:   body,
			Env:    env,
		}
	}))

	e.globalEnv.SetFunction("defun", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 3 {
			return "error: defun requiere nombre, parámetros y cuerpo"
		}
		funcName, ok := args[0].(LispSymbol)
		if !ok {
			return "error: defun requiere un símbolo como nombre"
		}
		paramsValue := args[1]
		body := args[2:]
		var params []LispSymbol
		if paramList, ok := paramsValue.(LispList); ok {
			for _, p := range paramList {
				if sym, ok := p.(LispSymbol); ok {
					params = append(params, sym)
				}
			}
		}
		userFunc := LispUserFunction{
			Params: params,
			Body:   body,
			Env:    env,
		}
		env.SetFunction(funcName, userFunc)
		return funcName
	}))

	e.globalEnv.SetFunction("defvar", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return "error: defvar requiere (nombre valor)"
		}
		varName, ok := args[0].(LispSymbol)
		if !ok {
			return "error: defvar requiere un símbolo como nombre"
		}
		valor := e.evalInternal(args[1], env)
		if _, exists := env.Lookup(varName); !exists {
			env.Set(varName, valor)
		}
		return varName
	}))

	e.globalEnv.SetFunction("defmacro", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 3 {
			return "error: defmacro requiere (nombre parámetros cuerpo)"
		}
		var macroName LispSymbol
		switch v := args[0].(type) {
		case LispSymbol:
			macroName = v
		case string:
			macroName = LispSymbol(v)
		default:
			return fmt.Sprintf("error: primer argumento debe ser símbolo, got %T", args[0])
		}
		var paramNames []LispSymbol
		var hasRest bool
		var restName LispSymbol
		if params, ok := args[1].(LispList); ok {
			for i, p := range params {
				if sym, ok := p.(LispSymbol); ok {
					s := string(sym)
					if s == "&rest" || s == "&body" {
						hasRest = true
						if i+1 < len(params) {
							if restSym, ok := params[i+1].(LispSymbol); ok {
								restName = restSym
							}
						}
						break
					}
					paramNames = append(paramNames, sym)
				}
			}
		}
		body := args[2:]
		macro := LispMacro(func(macroArgs []LispValue, macroEnv *LispEnvironment) LispValue {
			newEnv := NewLispEnvironment(macroEnv)
			if hasRest && restName != "" {
				for i := 0; i < len(paramNames); i++ {
					if i < len(macroArgs) {
						newEnv.Set(paramNames[i], macroArgs[i])
					} else {
						newEnv.Set(paramNames[i], nil)
					}
				}
				restArgs := make(LispList, 0)
				for i := len(paramNames); i < len(macroArgs); i++ {
					restArgs = append(restArgs, macroArgs[i])
				}
				newEnv.Set(restName, restArgs)
			} else {
				for i, p := range paramNames {
					if i < len(macroArgs) {
						newEnv.Set(p, macroArgs[i])
					} else {
						newEnv.Set(p, nil)
					}
				}
			}
			var expansion LispValue = nil
			for _, expr := range body {
				expansion = e.evalInternal(expr, newEnv)
			}
			return expansion
		})
		e.globalEnv.SetFunction(macroName, macro)
		fmt.Printf("📦 Macro definida: %s\n", macroName)
		return macroName
	}))

	e.globalEnv.SetFunction("macroexpand-1", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return "error: macroexpand-1 requiere expresión"
		}
		expr := args[0]
		list, ok := expr.(LispList)
		if !ok || len(list) == 0 {
			return expr
		}
		first, ok := list[0].(LispSymbol)
		if !ok {
			return expr
		}
		if macroValue, exists := e.globalEnv.functions[first]; exists {
			if macroFunc, isMacro := macroValue.(LispMacro); isMacro {
				expanded := macroFunc(list[1:], e.globalEnv)
				if expandedList, ok := expanded.(LispList); ok && len(expandedList) > 0 {
					if q, ok := expandedList[0].(LispSymbol); ok && q == "quasiquote" {
						return e.expandQuasiquote(expandedList[1], e.globalEnv)
					}
				}
				return expanded
			}
		}
		return expr
	}))

	e.globalEnv.SetFunction("list-macros", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		result := make(LispList, 0)
		for k, v := range env.functions {
			if _, ok := v.(LispMacro); ok {
				result = append(result, k)
			}
		}
		return result
	}))

	var gensymCounter = 0
	e.globalEnv.SetFunction("gensym", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		gensymCounter++
		return LispSymbol(fmt.Sprintf("G%d", gensymCounter))
	}))

	e.globalEnv.SetFunction("let", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return nil
		}
		bindings, ok := args[0].(LispList)
		if !ok {
			return nil
		}
		newEnv := NewLispEnvironment(env)
		for _, binding := range bindings {
			if pair, ok := binding.(LispList); ok && len(pair) >= 2 {
				varName, ok := pair[0].(LispSymbol)
				if ok {
					val := e.evalInternal(pair[1], env)
					newEnv.Set(varName, val)
				}
			}
		}
		var result LispValue = nil
		for i := 1; i < len(args); i++ {
			result = e.evalInternal(args[i], newEnv)
		}
		return result
	}))

	e.globalEnv.SetFunction("let*", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return nil
		}
		bindings, ok := args[0].(LispList)
		if !ok {
			return nil
		}
		newEnv := NewLispEnvironment(env)
		for _, binding := range bindings {
			if pair, ok := binding.(LispList); ok && len(pair) >= 2 {
				if varName, ok := pair[0].(LispSymbol); ok {
					val := e.evalInternal(pair[1], newEnv)
					newEnv.Set(varName, val)
				}
			}
		}
		var result LispValue = nil
		for i := 1; i < len(args); i++ {
			result = e.evalInternal(args[i], newEnv)
		}
		return result
	}))

	e.globalEnv.Set("t", true)
	e.globalEnv.Set("nil", nil)

	// === FUNCIONES DE UTILIDAD GENERAL ===
	e.globalEnv.SetFunction("generar-uuid", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		return generarUUID()
	}))

	e.globalEnv.SetFunction("host-id", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if e.nodo.host == nil {
			return "error: host no inicializado"
		}
		return e.nodo.host.ID().String()
	}))

	e.globalEnv.SetFunction("random", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) == 0 {
			return mathrand.Float64()
		}
		max := toFloat(e.evalInternal(args[0], env))
		return mathrand.Float64() * max
	}))

	e.globalEnv.SetFunction("range", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return LispList{}
		}
		n := int(toFloat(e.evalInternal(args[0], env)))
		if n < 0 {
			return LispList{}
		}
		result := make(LispList, n)
		for i := 0; i < n; i++ {
			result[i] = float64(i)
		}
		return result
	}))

	e.globalEnv.SetFunction("number->string", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return ""
		}
		return fmt.Sprintf("%v", e.evalInternal(args[0], env))
	}))

	e.globalEnv.SetFunction("string->number", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return 0.0
		}
		s := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0.0
		}
		return f
	}))

	e.globalEnv.SetFunction("sha256", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return ""
		}
		data := []byte(fmt.Sprintf("%v", e.evalInternal(args[0], env)))
		hash := sha256.Sum256(data)
		return hex.EncodeToString(hash[:])
	}))

	e.globalEnv.SetFunction("embedding", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return LispList{}
		}
		text := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		hash := sha256.Sum256([]byte(text))
		result := make(LispList, len(hash))
		for i, b := range hash {
			result[i] = float64(b) / 255.0
		}
		return result
	}))

	e.globalEnv.SetFunction("tokenizar", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return LispList{}
		}
		text := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		tokens := strings.Fields(text)
		result := make(LispList, len(tokens))
		for i, t := range tokens {
			result[i] = t
		}
		return result
	}))

	// === FUNCIONES DE GESTIÓN DE AGENTES ===
	e.globalEnv.SetFunction("crear-agente", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return "error: id requerido"
		}
		agentID := strings.Trim(fmt.Sprintf("%v", e.evalInternal(args[0], env)), "\"")
		e.nodo.mu.Lock()
		if _, existe := e.nodo.agentes[agentID]; !existe {
			e.nodo.agentes[agentID] = &Agente{
				ID:           agentID,
				RootCID:      "",
				UltimaActual: time.Now().Unix(),
				BalanceUTXO:  1000.0,
			}
			e.nodo.mu.Unlock()
			e.nodo.Auditoria("AGENTE_CREADO", "ID: "+agentID)
			e.nodo.PersistirLocamente()
			e.nodo.SincronizarConPares()
			// Emitir pulso
			go e.nodo.broadcastPulse("agent_created", map[string]interface{}{
				"id":   agentID,
				"root": "",
				"time": time.Now().Unix(),
			})
			return "Agente " + agentID + " creado"
		}
		e.nodo.mu.Unlock()
		return "error: ya existe"
	}))

	e.globalEnv.SetFunction("set-agent-root", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return "error: requiere id y cid"
		}
		agentID := strings.Trim(fmt.Sprintf("%v", e.evalInternal(args[0], env)), "\"")
		cidStr := strings.Trim(fmt.Sprintf("%v", e.evalInternal(args[1], env)), "\"")
		e.nodo.mu.Lock()
		if a, ok := e.nodo.agentes[agentID]; ok {
			a.RootCID = cidStr
			a.UltimaActual = time.Now().Unix()
		}
		e.nodo.mu.Unlock()
		e.nodo.PersistirLocamente()
		e.nodo.SincronizarConPares()
		go e.nodo.broadcastPulse("root_updated", map[string]interface{}{
			"id":   agentID,
			"root": cidStr,
			"time": time.Now().Unix(),
		})
		return "Root actualizado"
	}))

	e.globalEnv.SetFunction("get-agent-root", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return "error: requiere id"
		}
		id := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		e.nodo.mu.RLock()
		defer e.nodo.mu.RUnlock()
		if a, ok := e.nodo.agentes[id]; ok {
			return a.RootCID
		}
		return ""
	}))

	e.globalEnv.SetFunction("get-agent-balance", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return 0.0
		}
		agentID := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		e.nodo.mu.RLock()
		defer e.nodo.mu.RUnlock()
		if a, ok := e.nodo.agentes[agentID]; ok {
			return a.BalanceUTXO
		}
		return 0.0
	}))

	e.globalEnv.SetFunction("register-name", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return "error"
		}
		alias := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		agentID := fmt.Sprintf("%v", e.evalInternal(args[1], env))
		e.nodo.mu.Lock()
		e.nodo.nombres[alias] = agentID
		e.nodo.mu.Unlock()
		e.nodo.Auditoria("DNS_REGISTRO", fmt.Sprintf("Alias: %s -> Agente: %s", alias, agentID))
		e.nodo.PersistirLocamente()
		e.nodo.DifundirActualizacionDNS(alias, agentID)
		go e.nodo.broadcastPulse("dns_registered", map[string]interface{}{
			"alias": alias,
			"agent": agentID,
			"time":  time.Now().Unix(),
		})
		return "OK"
	}))

	// === FUNCIONES DE PUBLICACIÓN Y SINCRONIZACIÓN ===
	e.globalEnv.SetFunction("publish-synaptic-update", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return "error: requiere mapa de actualización"
		}
		updateMap, ok := args[0].(map[string]interface{})
		if !ok {
			return "error: se esperaba un mapa (asociativo)"
		}
		update := make(map[string]string)
		for k, v := range updateMap {
			update[k] = fmt.Sprintf("%v", v)
		}
		data, err := json.Marshal(update)
		if err != nil {
			return fmt.Sprintf("error serializando: %v", err)
		}
		if e.nodo.topic != nil {
			if err := e.nodo.topic.Publish(e.nodo.ctx, data); err != nil {
				return fmt.Sprintf("error publicando: %v", err)
			}
			// También emitir por pulso
			go e.nodo.broadcastPulse("synaptic_update", update)
			return "synaptic_update publicada"
		}
		return "error: topic no disponible"
	}))

	// === FUNCIONES IPFS ===
	e.globalEnv.SetFunction("ipfs-add", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return "error: requiere datos"
		}
		data := []byte(fmt.Sprintf("%v", e.evalInternal(args[0], env)))
		cidStr, err := e.nodo.GenerarCID(data)
		if err != nil {
			return fmt.Sprintf("error: %v", err)
		}
		e.nodo.AnunciarNuevoBloque(cidStr)
		return cidStr
	}))

	e.globalEnv.SetFunction("fetch-cid", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return "error: requiere cid"
		}
		cidStr := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		data, err := e.nodo.BuscarContenidoPorCID(cidStr)
		if err != nil {
			return fmt.Sprintf("error: %v", err)
		}
		return string(data)
	}))

	e.globalEnv.SetFunction("to-json", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return "ERROR: falta argumento"
		}
		val := e.evalInternal(args[0], env)
		jsonBytes, err := json.Marshal(val)
		if err != nil {
			return fmt.Sprintf("ERROR: %v", err)
		}
		return string(jsonBytes)
	}))

	e.globalEnv.SetFunction("from-json", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return "ERROR: falta argumento"
		}
		jsonStr := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		var result interface{}
		if err := json.Unmarshal([]byte(jsonStr), &result); err != nil {
			return fmt.Sprintf("ERROR: %v", err)
		}
		return result
	}))

	e.globalEnv.SetFunction("connect-to-peer", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return "error: se requiere la multiaddr del peer"
		}
		addrStr, ok := args[0].(string)
		if !ok {
			return "error: la multiaddr debe ser un string"
		}
		addr, err := multiaddr.NewMultiaddr(addrStr)
		if err != nil {
			return fmt.Sprintf("error al parsear multiaddr: %v", err)
		}
		peerInfo, err := peer.AddrInfoFromP2pAddr(addr)
		if err != nil {
			return fmt.Sprintf("error al obtener info del peer: %v", err)
		}
		ctx, cancel := context.WithTimeout(e.nodo.ctx, 10*time.Second)
		defer cancel()
		if err := e.nodo.host.Connect(ctx, *peerInfo); err != nil {
			return fmt.Sprintf("error al conectar: %v", err)
		}
		return fmt.Sprintf("conectado a %s", peerInfo.ID.String())
	}))

	// === FUNCIONES DE IA Y NEURONAS ===
	e.globalEnv.SetFunction("neuron-state", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if e.nodo.neuralState == nil {
			return "No inicializado"
		}
		return fmt.Sprintf("Membrane:%.4f Threshold:%.4f LeakRate:%.4f Type:%s Synapses:%d LastSpike:%d",
			e.nodo.neuralState.MembranePotential,
			e.nodo.neuralState.SpikeThreshold,
			e.nodo.neuralState.LeakRate,
			e.nodo.neuralState.NeuronType,
			len(e.nodo.neuralState.Synapses),
			e.nodo.neuralState.LastSpikeTime)
	}))

	e.globalEnv.SetFunction("neuron-stats", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if e.nodo.neuralState == nil {
			return "No inicializado"
		}
		avgWeight := 0.0
		totalFires := int64(0)
		for _, s := range e.nodo.neuralState.Synapses {
			avgWeight += s.Weight
			totalFires += s.SuccessfulFires
		}
		if len(e.nodo.neuralState.Synapses) > 0 {
			avgWeight /= float64(len(e.nodo.neuralState.Synapses))
		}
		return fmt.Sprintf("Type:%s Membrane:%.4f Threshold:%.4f Leak:%.4f Synapses:%d AvgWeight:%.4f TotalSpikes:%d",
			e.nodo.neuralState.NeuronType,
			e.nodo.neuralState.MembranePotential,
			e.nodo.neuralState.SpikeThreshold,
			e.nodo.neuralState.LeakRate,
			len(e.nodo.neuralState.Synapses),
			avgWeight,
			totalFires)
	}))

	e.globalEnv.SetFunction("sigmoid", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return 0.0
		}
		x := toFloat(args[0])
		return 1.0 / (1.0 + math.Exp(-x))
	}))

	e.globalEnv.SetFunction("local-inference", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return 0.0
		}
		input := toFloat(args[0])
		if e.nodo.neuralState == nil {
			return input
		}
		potencial := input
		for _, syn := range e.nodo.neuralState.Synapses {
			potencial += syn.Weight * 0.1
		}
		return 1.0 / (1.0 + math.Exp(-potencial))
	}))

	e.globalEnv.SetFunction("connect-to-neuron", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return "error: requiere target"
		}
		target := fmt.Sprintf("%v", args[0])
		initialWeight := 0.5
		if len(args) >= 2 {
			initialWeight = toFloat(args[1])
		}
		if initialWeight < 0 {
			initialWeight = 0
		}
		if initialWeight > 1 {
			initialWeight = 1
		}
		e.nodo.mu.Lock()
		if e.nodo.neuralState == nil {
			e.nodo.neuralState = &NeuralState{
				Synapses: make(map[string]SynapticWeight),
			}
		}
		e.nodo.neuralState.Synapses[target] = SynapticWeight{
			TargetNeuronID: target,
			Weight:         initialWeight,
			LastUpdated:    time.Now().Unix(),
		}
		e.nodo.mu.Unlock()
		update := map[string]string{
			"tipo":          "synaptic_update",
			"neuronas_pre":  e.nodo.host.ID().String(),
			"neuronas_post": target,
			"exito":         "true",
			"peso":          fmt.Sprintf("%f", initialWeight),
		}
		if data, err := json.Marshal(update); err == nil && e.nodo.topic != nil {
			go e.nodo.topic.Publish(e.nodo.ctx, data)
		}
		go e.nodo.broadcastPulse("synaptic_update", update)
		return fmt.Sprintf("Conectado a %s con peso %.2f", target, initialWeight)
	}))

	e.globalEnv.SetFunction("list-synapses", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if e.nodo.neuralState == nil || len(e.nodo.neuralState.Synapses) == 0 {
			return "No hay sinapsis"
		}
		result := "Sinapsis:\n"
		for target, syn := range e.nodo.neuralState.Synapses {
			result += fmt.Sprintf("  -> %s : peso=%.4f (spikes=%d)\n", target, syn.Weight, syn.SuccessfulFires)
		}
		return result
	}))

	e.globalEnv.SetFunction("hebbian-update", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return "error: requiere (target tasa)"
		}
		target := fmt.Sprintf("%v", args[0])
		tasa := toFloat(args[1])
		if tasa <= 0 {
			tasa = 0.01
		}
		if tasa > 1 {
			tasa = 0.1
		}
		e.nodo.mu.Lock()
		defer e.nodo.mu.Unlock()
		if e.nodo.neuralState == nil {
			return "error: neurona no inicializada"
		}
		if syn, ok := e.nodo.neuralState.Synapses[target]; ok {
			oldWeight := syn.Weight
			newWeight := oldWeight + tasa*(1-oldWeight)
			if newWeight > 1 {
				newWeight = 1
			}
			syn.Weight = newWeight
			syn.SuccessfulFires++
			syn.LastUpdated = time.Now().Unix()
			e.nodo.neuralState.Synapses[target] = syn
			go func() {
				update := map[string]string{
					"tipo":             "synaptic_update",
					"neuronas_pre":     e.nodo.host.ID().String(),
					"neuronas_post":    target,
					"exito":            "true",
					"tasa_aprendizaje": fmt.Sprintf("%f", tasa),
				}
				if data, err := json.Marshal(update); err == nil && e.nodo.topic != nil {
					e.nodo.topic.Publish(e.nodo.ctx, data)
				}
				go e.nodo.broadcastPulse("synaptic_update", update)
			}()
			return fmt.Sprintf("Hebbian update: %.4f -> %.4f", oldWeight, newWeight)
		}
		return fmt.Sprintf("Sinapsis no encontrada: %s", target)
	}))

	e.globalEnv.SetFunction("set-synaptic-weight", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return "error: requiere (target peso)"
		}
		target := fmt.Sprintf("%v", args[0])
		weight := toFloat(args[1])
		if weight < 0 {
			weight = 0
		}
		if weight > 1 {
			weight = 1
		}
		e.nodo.mu.Lock()
		defer e.nodo.mu.Unlock()
		if e.nodo.neuralState == nil {
			return "error: neurona no inicializada"
		}
		if syn, ok := e.nodo.neuralState.Synapses[target]; ok {
			oldWeight := syn.Weight
			syn.Weight = weight
			syn.LastUpdated = time.Now().Unix()
			e.nodo.neuralState.Synapses[target] = syn
			go e.nodo.persistirEstadoNeuronal()
			return fmt.Sprintf("Peso actualizado: %.4f -> %.4f", oldWeight, weight)
		}
		return fmt.Sprintf("Sinapsis no encontrada: %s", target)
	}))

	// === FUNCIONES DE MEMORIA ===
	e.globalEnv.SetFunction("memorize", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return "error: requiere datos"
		}
		var dataStr string
		switch v := args[0].(type) {
		case string:
			dataStr = v
		case LispSymbol:
			dataStr = string(v)
		default:
			dataStr = fmt.Sprintf("%v", v)
		}
		dataStr = strings.Trim(dataStr, "\"")
		if dataStr == "" {
			return "error: datos vacíos"
		}
		cidStr, err := e.nodo.GenerarCID([]byte(dataStr))
		if err != nil {
			return fmt.Sprintf("error al generar CID: %v", err)
		}
		e.nodo.Auditoria("MEMORIA_GUARDADA", fmt.Sprintf("CID: %s | Data: %s", cidStr, dataStr))
		go func() {
			if e.nodo.topic != nil {
				msg := map[string]string{
					"tipo":    "memory_distributed",
					"cid":     cidStr,
					"content": dataStr,
					"origin":  e.nodo.host.ID().String(),
					"ttl":     "3",
				}
				if data, err := json.Marshal(msg); err == nil {
					e.nodo.topic.Publish(e.nodo.ctx, data)
				}
				go e.nodo.broadcastPulse("memory_distributed", msg)
			}
		}()
		return cidStr
	}))

	e.globalEnv.SetFunction("recall", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return "error: requiere consulta"
		}
		var query string
		switch v := args[0].(type) {
		case string:
			query = v
		case LispSymbol:
			query = string(v)
		default:
			query = fmt.Sprintf("%v", v)
		}
		query = strings.Trim(query, "\"")
		if query == "" {
			return "error: consulta vacía"
		}
		e.nodo.mu.RLock()
		defer e.nodo.mu.RUnlock()
		for cid, data := range e.nodo.blockstore {
			dataStr := string(data)
			if strings.Contains(strings.ToLower(dataStr), strings.ToLower(query)) ||
				strings.Contains(strings.ToLower(cid), strings.ToLower(query)) {
				if len(dataStr) > 1000 {
					dataStr = dataStr[:1000] + "..."
				}
				return dataStr
			}
		}
		return "No encontrado"
	}))

	// === FUNCIONES ZYRION ===
	e.globalEnv.SetFunction("expandir-fractal", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return "error: requiere topologia y profundidad"
		}
		topo, ok := args[0].(LispList)
		if !ok {
			return "error: topologia debe ser una lista"
		}
		profundidad := int(toFloat(e.evalInternal(args[1], env)))
		if profundidad <= 0 {
			return topo
		}
		result := make(LispList, len(topo))
		for i, node := range topo {
			if nodeList, ok := node.(LispList); ok {
				expandedNode := make(LispList, len(nodeList))
				for j, val := range nodeList {
					if valFloat, ok := val.(float64); ok && valFloat < 0 {
						expandedNode[j] = valFloat
					} else {
						subArgs := []LispValue{val, float64(profundidad - 1)}
						subResult := e.apply(e.globalEnv.functions[LispSymbol("expandir-fractal")], subArgs, env)
						expandedNode[j] = subResult
					}
				}
				result[i] = expandedNode
			} else {
				result[i] = node
			}
		}
		return result
	}))

	e.globalEnv.SetFunction("zyrion", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return 0.0
		}
		list, ok := args[0].(LispList)
		if !ok {
			return 0.0
		}
		if len(list) == 0 {
			return 0.0
		}
		sum := 0.0
		for _, v := range list {
			sum += toFloat(v)
		}
		promedio := sum / float64(len(list))
		if promedio < 0.33 {
			return 0.0
		} else if promedio < 0.66 {
			return 1.0
		}
		return 2.0
	}))

	e.globalEnv.SetFunction("zyrion-network", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return "error: se requieren topology y externals"
		}
		topology, ok := args[0].(LispList)
		if !ok {
			return fmt.Sprintf("error: topology debe ser una lista, got %T", args[0])
		}
		for i, item := range topology {
			if _, ok := item.(LispList); !ok {
				return fmt.Sprintf("error: topology[%d] no es una lista, got %T", i, item)
			}
		}
		externals, ok := args[1].(LispList)
		if !ok {
			return fmt.Sprintf("error: externals debe ser una lista, got %T", args[1])
		}
		extVals := make([]float64, len(externals))
		for i, v := range externals {
			f := toFloat(v)
			if f != 0 && f != 1 && f != 2 {
				f = 0
			}
			extVals[i] = f
		}
		results := make([]float64, len(topology))
		for i, topItem := range topology {
			inputs, ok := topItem.(LispList)
			if !ok {
				return fmt.Sprintf("error: topology[%d] no es una lista", i)
			}
			var entradas []float64
			peso := 1.0
			if e.nodo.neuralState != nil {
				targetID := fmt.Sprintf("neurona-%d", i)
				for key, syn := range e.nodo.neuralState.Synapses {
					if strings.Contains(key, targetID) || strings.Contains(syn.TargetNeuronID, targetID) {
						peso = syn.Weight
						break
					}
				}
				if peso == 1.0 && len(e.nodo.neuralState.Synapses) > 0 {
					for _, syn := range e.nodo.neuralState.Synapses {
						peso = syn.Weight
						break
					}
				}
			}
			for _, idxVal := range inputs {
				idx := int(toFloat(idxVal))
				if idx < 0 {
					extIdx := -idx - 1
					if extIdx >= 0 && extIdx < len(extVals) {
						entradas = append(entradas, extVals[extIdx]*peso)
					} else {
						entradas = append(entradas, 0)
					}
				} else {
					if idx >= 0 && idx < len(results) {
						entradas = append(entradas, results[idx]*peso)
					} else {
						entradas = append(entradas, 0)
					}
				}
			}
			zyrionFn, _ := e.globalEnv.LookupFunction("zyrion")
			if zyrionFn == nil {
				return "error: función zyrion no encontrada"
			}
			inputList := floatSliceToList(entradas)
			res := e.apply(zyrionFn, []LispValue{inputList}, env)
			var rFloat float64
			switch v := res.(type) {
			case float64:
				rFloat = v
			default:
				rFloat = 0
			}
			results[i] = rFloat
		}
		return floatSliceToList(results)
	}))

	e.globalEnv.SetFunction("topologia-aleatoria", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return "error: requiere nodos y entradas"
		}
		nodos := int(toFloat(e.evalInternal(args[0], env)))
		entradas := int(toFloat(e.evalInternal(args[1], env)))
		if nodos <= 0 || entradas <= 0 {
			return LispList{}
		}
		result := make(LispList, nodos)
		for i := 0; i < nodos; i++ {
			numConns := 1 + mathrand.Intn(3)
			conns := make(LispList, numConns)
			for j := 0; j < numConns; j++ {
				if mathrand.Float64() < 0.7 {
					idx := -(1 + mathrand.Intn(entradas))
					conns[j] = float64(idx)
				} else {
					if i > 0 {
						conns[j] = float64(mathrand.Intn(i))
					} else {
						conns[j] = float64(-(1 + mathrand.Intn(entradas)))
					}
				}
			}
			result[i] = conns
		}
		return result
	}))

	// === FUNCIONES DE ALTO NIVEL PARA LLM ===
	e.globalEnv.SetFunction("crear-capa-lineal", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 3 {
			return "error: se requiere (nombre entrada salida)"
		}
		nombre := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		entrada := int(toFloat(e.evalInternal(args[1], env)))
		salida := int(toFloat(e.evalInternal(args[2], env)))
		if entrada <= 0 || salida <= 0 {
			return "error: entrada y salida deben ser positivos"
		}

		createCmd := fmt.Sprintf(`(crear-agente "%s")`, nombre)
		if _, err := e.Eval(createCmd); err != nil {
			return fmt.Sprintf("error creando agente: %v", err)
		}

		topo := make(LispList, salida)
		for i := 0; i < salida; i++ {
			numConns := 2 + mathrand.Intn(4)
			conns := make(LispList, numConns)
			for j := 0; j < numConns; j++ {
				if mathrand.Float64() < 0.4 && i > 0 {
					conns[j] = float64(-(i + 1))
				} else if mathrand.Float64() < 0.6 {
					idx := -(1 + mathrand.Intn(entrada))
					conns[j] = float64(idx)
				} else {
					if salida > 1 {
						other := mathrand.Intn(salida)
						conns[j] = float64(other)
					} else {
						conns[j] = float64(-1)
					}
				}
			}
			topo[i] = conns
		}

		expandFn, _ := e.globalEnv.LookupFunction("expandir-fractal")
		if expandFn == nil {
			return "error: expandir-fractal no encontrada"
		}
		expanded := e.apply(expandFn, []LispValue{topo, float64(2)}, env)

		topoJSON, err := json.Marshal(expanded)
		if err != nil {
			return fmt.Sprintf("error serializando topología: %v", err)
		}
		cidStr, err := e.nodo.GenerarCID(topoJSON)
		if err != nil {
			return fmt.Sprintf("error generando CID: %v", err)
		}
		setRootCmd := fmt.Sprintf(`(set-agent-root "%s" "%s")`, nombre, cidStr)
		if _, err := e.Eval(setRootCmd); err != nil {
			return fmt.Sprintf("error asignando root: %v", err)
		}
		return nombre
	}))

	e.globalEnv.SetFunction("crear-modelo", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return "error: se requiere (nombre lista-de-capas)"
		}
		nombre := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		capasVal := e.evalInternal(args[1], env)
		capasList, ok := capasVal.(LispList)
		if !ok {
			return "error: segundo argumento debe ser una lista de IDs de capas"
		}

		createCmd := fmt.Sprintf(`(crear-agente "%s")`, nombre)
		if _, err := e.Eval(createCmd); err != nil {
			return fmt.Sprintf("error creando modelo: %v", err)
		}
		data := map[string]interface{}{
			"capas": capasList,
			"tipo":  "modelo-llm",
		}
		jsonData, _ := json.Marshal(data)
		cidStr, err := e.nodo.GenerarCID(jsonData)
		if err != nil {
			return fmt.Sprintf("error generando CID: %v", err)
		}
		setRootCmd := fmt.Sprintf(`(set-agent-root "%s" "%s")`, nombre, cidStr)
		if _, err := e.Eval(setRootCmd); err != nil {
			return fmt.Sprintf("error asignando root: %v", err)
		}
		return nombre
	}))

	e.globalEnv.SetFunction("inferir", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return "error: se requiere (modelo-id entrada)"
		}
		modeloID := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		entradaVal := e.evalInternal(args[1], env)
		entradaList, ok := entradaVal.(LispList)
		if !ok {
			return "error: entrada debe ser una lista de números"
		}

		rootCID := ""
		e.nodo.mu.RLock()
		if a, ok := e.nodo.agentes[modeloID]; ok {
			rootCID = a.RootCID
		}
		e.nodo.mu.RUnlock()
		if rootCID == "" {
			return "error: modelo no encontrado o sin root"
		}

		modelData, err := e.nodo.BuscarContenidoPorCID(rootCID)
		if err != nil {
			return fmt.Sprintf("error obteniendo modelo: %v", err)
		}
		var modelInfo map[string]interface{}
		if err := json.Unmarshal(modelData, &modelInfo); err != nil {
			return fmt.Sprintf("error parseando modelo: %v", err)
		}
		capasInterfaz, ok := modelInfo["capas"]
		if !ok {
			return "error: modelo sin capas"
		}
		capasList, ok := capasInterfaz.([]interface{})
		if !ok {
			return "error: capas no es lista"
		}

		actual := entradaList
		for _, capaIDif := range capasList {
			capaID := fmt.Sprintf("%v", capaIDif)

			e.nodo.mu.RLock()
			capaRoot := ""
			if a, ok := e.nodo.agentes[capaID]; ok {
				capaRoot = a.RootCID
			}
			e.nodo.mu.RUnlock()
			if capaRoot == "" {
				return fmt.Sprintf("error: capa %s sin root", capaID)
			}

			topoData, err := e.nodo.BuscarContenidoPorCID(capaRoot)
			if err != nil {
				return fmt.Sprintf("error obteniendo topología de capa %s: %v", capaID, err)
			}

			var raw interface{}
			if err := json.Unmarshal(topoData, &raw); err != nil {
				return fmt.Sprintf("error parseando topología JSON: %v", err)
			}
			topo := convertToLispValue(raw)
			topoList, ok := topo.(LispList)
			if !ok {
				return "error: topología no es lista"
			}

			zyrionNetFn, _ := e.globalEnv.LookupFunction("zyrion-network")
			if zyrionNetFn == nil {
				return "error: zyrion-network no encontrada"
			}
			res := e.apply(zyrionNetFn, []LispValue{topoList, actual}, env)
			resList, ok := res.(LispList)
			if !ok || len(resList) == 0 {
				return "error: zyrion-network no devolvió lista"
			}
			actual = resList
		}
		return actual
	}))

	e.globalEnv.SetFunction("entrenar-hebbiano", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 4 {
			return "error: se requiere (modelo-id dataset epochs tasa)"
		}
		modeloID := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		datasetVal := e.evalInternal(args[1], env)
		epochs := int(toFloat(e.evalInternal(args[2], env)))
		tasa := toFloat(e.evalInternal(args[3], env))
		if tasa <= 0 {
			tasa = 0.01
		}
		datasetList, ok := datasetVal.(LispList)
		if !ok {
			return "error: dataset debe ser una lista de pares (input target)"
		}

		rootCID := ""
		e.nodo.mu.RLock()
		if a, ok := e.nodo.agentes[modeloID]; ok {
			rootCID = a.RootCID
		}
		e.nodo.mu.RUnlock()
		if rootCID == "" {
			return "error: modelo no encontrado"
		}

		modelData, err := e.nodo.BuscarContenidoPorCID(rootCID)
		if err != nil {
			return fmt.Sprintf("error obteniendo modelo: %v", err)
		}
		var modelInfo map[string]interface{}
		json.Unmarshal(modelData, &modelInfo)
		capasInterfaz, _ := modelInfo["capas"]
		capasList, _ := capasInterfaz.([]interface{})

		inferFn, _ := e.globalEnv.LookupFunction("inferir")
		if inferFn == nil {
			return "error: inferir no encontrada"
		}
		zyrionFn, _ := e.globalEnv.LookupFunction("zyrion")
		if zyrionFn == nil {
			return "error: zyrion no encontrada"
		}
		pubFn, _ := e.globalEnv.LookupFunction("publish-synaptic-update")
		if pubFn == nil {
			return "error: publish-synaptic-update no encontrada"
		}

		for epoch := 0; epoch < epochs; epoch++ {
			for _, ejemplo := range datasetList {
				pair, ok := ejemplo.(LispList)
				if !ok || len(pair) < 2 {
					continue
				}
				input := pair[0]
				target := pair[1]

				output := e.apply(inferFn, []LispValue{modeloID, input}, env)
				errorVal := e.apply(zyrionFn, []LispValue{output, target}, env)
				exito := "false"
				if toFloat(errorVal) == 0 {
					exito = "true"
				}

				for _, capaIDif := range capasList {
					capaID := fmt.Sprintf("%v", capaIDif)
					update := map[string]interface{}{
						"tipo":             "synaptic_update",
						"neuronas_pre":     e.nodo.host.ID().String(),
						"neuronas_post":    capaID,
						"exito":            exito,
						"tasa_aprendizaje": fmt.Sprintf("%f", tasa),
					}
					e.apply(pubFn, []LispValue{update}, env)
				}
			}
		}
		return "entrenamiento completado"
	}))

	// FUNCIONES AUXILIARES
	e.globalEnv.SetFunction("drop", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return "error: drop requiere (n lista)"
		}
		nVal := e.evalInternal(args[0], env)
		n, ok := nVal.(float64)
		if !ok {
			return "error: primer argumento debe ser un número"
		}
		listVal := e.evalInternal(args[1], env)
		list, ok := listVal.(LispList)
		if !ok {
			return "error: segundo argumento debe ser una lista"
		}
		nInt := int(n)
		if nInt <= 0 {
			return list
		}
		if nInt >= len(list) {
			return LispList{}
		}
		return list[nInt:]
	}))

	e.globalEnv.SetFunction("elemento", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return "error: elemento requiere (lista n)"
		}
		listVal := e.evalInternal(args[0], env)
		list, ok := listVal.(LispList)
		if !ok {
			return "error: primer argumento debe ser una lista"
		}
		nVal := e.evalInternal(args[1], env)
		n, ok := nVal.(float64)
		if !ok {
			return "error: segundo argumento debe ser un número"
		}
		nInt := int(n)
		if nInt < 0 || nInt >= len(list) {
			return nil
		}
		return list[nInt]
	}))

	e.globalEnv.SetFunction("similitud", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return 0.0
		}
		text1 := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		text2 := fmt.Sprintf("%v", e.evalInternal(args[1], env))
		hash1 := sha256.Sum256([]byte(text1))
		hash2 := sha256.Sum256([]byte(text2))
		emb1 := make(LispList, len(hash1))
		emb2 := make(LispList, len(hash2))
		for i, b := range hash1 {
			emb1[i] = float64(b) / 255.0
		}
		for i, b := range hash2 {
			emb2[i] = float64(b) / 255.0
		}
		t1 := make(LispList, len(emb1))
		t2 := make(LispList, len(emb2))
		for i, v := range emb1 {
			f := toFloat(v)
			if f < 0.33 {
				t1[i] = 0.0
			} else if f < 0.66 {
				t1[i] = 1.0
			} else {
				t1[i] = 2.0
			}
		}
		for i, v := range emb2 {
			f := toFloat(v)
			if f < 0.33 {
				t2[i] = 0.0
			} else if f < 0.66 {
				t2[i] = 1.0
			} else {
				t2[i] = 2.0
			}
		}
		iguales := 0
		total := len(t1)
		if len(t2) < total {
			total = len(t2)
		}
		for i := 0; i < total; i++ {
			if toFloat(t1[i]) == toFloat(t2[i]) {
				iguales++
			}
		}
		if total == 0 {
			return 0.0
		}
		return float64(iguales) / float64(total)
	}))

	e.globalEnv.SetFunction("buscar", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return "error: buscar requiere un mensaje"
		}
		msg := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		respuestasVal, exists := env.Lookup("respuestas")
		if !exists {
			return "error: no hay base de conocimiento (respuestas)"
		}
		respuestasList, ok := respuestasVal.(LispList)
		if !ok || len(respuestasList) == 0 {
			return "error: respuestas no es una lista válida"
		}
		mejorResp := "No entiendo"
		mejorSim := 0.0
		for _, item := range respuestasList {
			pair, ok := item.(LispList)
			if !ok || len(pair) < 2 {
				continue
			}
			palabra := fmt.Sprintf("%v", pair[0])
			respuesta := fmt.Sprintf("%v", pair[1])
			simVal := e.apply(e.globalEnv.functions["similitud"], []LispValue{msg, palabra}, env)
			sim := toFloat(simVal)
			if sim > mejorSim {
				mejorSim = sim
				mejorResp = respuesta
			}
		}
		if mejorSim > 0.1 {
			return mejorResp
		}
		return "No entiendo"
	}))

	e.globalEnv.SetFunction("guardar-historial-nativo", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return "error: guardar-historial-nativo requiere (msg respuesta)"
		}
		msg := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		resp := fmt.Sprintf("%v", e.evalInternal(args[1], env))
		var historial LispList
		if val, ok := env.Lookup("historial"); ok {
			if list, ok := val.(LispList); ok {
				historial = list
			}
		}
		nuevo := LispList{msg, resp}
		historial = append(LispList{nuevo}, historial...)
		if len(historial) > 10 {
			historial = historial[:10]
		}
		env.Set("historial", historial)
		return "OK"
	}))

	e.globalEnv.SetFunction("ver-historial", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if val, ok := env.Lookup("historial"); ok {
			if list, ok := val.(LispList); ok {
				if len(list) == 0 {
					return "No hay historial"
				}
				var result strings.Builder
				for _, item := range list {
					if pair, ok := item.(LispList); ok && len(pair) >= 2 {
						result.WriteString(fmt.Sprintf("Usuario: %v\nIA: %v\n", pair[0], pair[1]))
					}
				}
				return result.String()
			}
		}
		return "No hay historial"
	}))

	e.globalEnv.SetFunction("limpiar-historial", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		env.Set("historial", LispList{})
		return "Historial limpiado"
	}))

	// === FUNCIONES DE VERIFICABLE CREDENTIALS Y SEGURIDAD ===
	e.globalEnv.SetFunction("sellar-documento", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return "error: requiere cid"
		}
		cidOriginal := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		fecha := time.Now().Format(time.RFC3339)

		vc := map[string]interface{}{
			"@context": []string{
				"https://www.w3.org/2018/credentials/v1",
				"https://w3id.org/security/suites/ed25519-2020/v1",
			},
			"id":           fmt.Sprintf("urn:uuid:%s", cidOriginal),
			"type":         []string{"VerifiableCredential", "PrismCertificate"},
			"issuer":       "did:prism:tec:institutional",
			"issuanceDate": fecha,
			"credentialSubject": map[string]interface{}{
				"id": func() string {
					if len(cidOriginal) > 16 {
						return cidOriginal[:16]
					}
					return cidOriginal
				}(),
				"documentCID": cidOriginal,
				"garante":     "Prism@.TEC - Garante de la Verdad Digital",
				"titular":     "Dayanis Pérez Soria",
				"sealType":    "PrismSeal",
				"timestamp":   fecha,
			},
		}

		canonicalBytes, err := canonicalizeJSON(vc)
		if err != nil {
			return fmt.Sprintf("error_canonicalize: %v", err)
		}

		firmaBytes, err := e.nodo.masterPrivKey.Sign(canonicalBytes)
		if err != nil {
			return fmt.Sprintf("error_firma: %v", err)
		}

		proof := map[string]interface{}{
			"type":               "Ed25519Signature2020",
			"created":            fecha,
			"verificationMethod": "did:prism:tec:institutional#key-1",
			"proofPurpose":       "assertionMethod",
			"proofValue":         hex.EncodeToString(firmaBytes),
		}

		vc["proof"] = proof

		finalVCBytes, err := canonicalizeJSON(vc)
		if err != nil {
			return fmt.Sprintf("error_final: %v", err)
		}

		certCID, err := e.nodo.GenerarCID(finalVCBytes)
		if err != nil {
			return fmt.Sprintf("error_cid: %v", err)
		}

		e.nodo.Auditoria("VC_EMITIDO", fmt.Sprintf("Doc: %s | VC: %s", cidOriginal, certCID))
		e.nodo.AnunciarNuevoBloque(certCID)
		return certCID
	}))

	e.globalEnv.SetFunction("revocar-certificado", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return "error: requiere cid y motivo"
		}
		if e.nodo.topic == nil {
			return "error: el nodo no está unido al tópico de la red"
		}
		if e.nodo.masterPrivKey == nil {
			return "error: clave maestra no cargada"
		}

		certCID := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		motivo := fmt.Sprintf("%v", e.evalInternal(args[1], env))
		fecha := time.Now().Format(time.RFC3339)

		mensaje := fmt.Sprintf("REVOKE|%s|%s", certCID, fecha)
		firma, err := e.nodo.masterPrivKey.Sign([]byte(mensaje))
		if err != nil {
			return "error_firma: " + err.Error()
		}

		revocationTicket := map[string]interface{}{
			"@context":     "https://www.w3.org/2018/credentials/v1",
			"id":           fmt.Sprintf("urn:uuid:%s", certCID),
			"type":         []string{"RevocationList2020Credential"},
			"issuer":       "did:prism:tec:institutional",
			"issuanceDate": fecha,
			"credentialSubject": map[string]interface{}{
				"id":                fmt.Sprintf("did:prism:%s", certCID[:16]),
				"revokedCredential": certCID,
				"revocationReason":  motivo,
				"revocationDate":    fecha,
			},
			"proof": map[string]interface{}{
				"type":               "Ed25519Signature2020",
				"created":            fecha,
				"verificationMethod": "did:prism:tec:institutional#key-1",
				"proofPurpose":       "assertionMethod",
				"jws":                hex.EncodeToString(firma),
			},
		}

		data, _ := json.Marshal(revocationTicket)
		revCID, _ := e.nodo.GenerarCID(data)
		e.nodo.Auditoria("VC_REVOCADO", fmt.Sprintf("VC: %s | Motivo: %s", certCID, motivo))

		update := map[string]string{"tipo": "revocacion_update", "cid": revCID}
		msg, _ := json.Marshal(update)
		if err := e.nodo.topic.Publish(e.nodo.ctx, msg); err != nil {
			return "error_difusion: " + err.Error()
		}
		return revCID
	}))

	e.globalEnv.SetFunction("zkp-prove", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return "error: requiere declaración y prueba"
		}
		statement := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		witness := fmt.Sprintf("%v", e.evalInternal(args[1], env))

		proofBytes := []byte(statement + witness)
		hash := make([]byte, 32)
		copy(hash, proofBytes[:32])

		return map[string]interface{}{
			"proof":     hex.EncodeToString(hash),
			"statement": statement,
			"type":      "simple-zkp-sha256",
		}
	}))

	e.globalEnv.SetFunction("humanity-proof", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		globalPoH.Lock()
		defer globalPoH.Unlock()

		if len(globalPoH.events) == 0 {
			return "No hay suficientes eventos de humanidad registrados"
		}

		var eventsData []byte
		for _, ev := range globalPoH.events {
			evData, _ := json.Marshal(ev)
			eventsData = append(eventsData, evData...)
		}

		hash := make([]byte, 32)
		copy(hash, eventsData[:32])

		proof := HumanityProof{
			SessionID: globalPoH.sessionID,
			Events:    globalPoH.events,
			FinalSig:  hex.EncodeToString(hash),
		}

		proofBytes, _ := json.Marshal(proof)
		proofCID, _ := e.nodo.GenerarCID(proofBytes)

		globalPoH.events = []PoHEvent{}

		return map[string]interface{}{
			"status":       "prueba_humanidad_generada",
			"proof_cid":    proofCID,
			"events_count": len(proof.Events),
			"session_id":   proof.SessionID,
		}
	}))

	e.globalEnv.SetFunction("emitir-sello-humanidad", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		globalPoH.Lock()
		defer globalPoH.Unlock()

		if globalPoH.sessionID == "" {
			globalPoH.sessionID = hex.EncodeToString([]byte(time.Now().String()))[:16]
		}

		eventType := "custom"
		metadata := ""
		if len(args) > 0 {
			eventType = fmt.Sprintf("%v", e.evalInternal(args[0], env))
		}
		if len(args) > 1 {
			metadata = fmt.Sprintf("%v", e.evalInternal(args[1], env))
		}

		event := PoHEvent{
			Timestamp: time.Now().Unix(),
			EventType: eventType,
			Metadata:  metadata,
		}

		globalPoH.events = append(globalPoH.events, event)

		return fmt.Sprintf("Evento de humanidad registrado (%d total)", len(globalPoH.events))
	}))

	// === FUNCIONES PARA EDITOR VISUAL Y WEB APPS ===
	e.globalEnv.SetFunction("generar-pagina-web", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return "error: requiere nombre-agente"
		}
		agenteID := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		html := generarHTMLBase(agenteID)
		cid, err := e.nodo.GenerarCID([]byte(html))
		if err != nil {
			return fmt.Sprintf("error: %v", err)
		}
		e.nodo.SetAgentRoot(agenteID, cid)
		return cid
	}))

	e.globalEnv.SetFunction("inventario-listar", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		resultado := make(LispList, 0)
		e.nodo.mu.RLock()
		defer e.nodo.mu.RUnlock()
		for cid := range e.nodo.blockstore {
			resultado = append(resultado, cid)
		}
		return resultado
	}))

	e.globalEnv.SetFunction("crear-relacion", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 3 {
			return "error: requiere tipo, origen y destino"
		}
		tipo := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		origen := fmt.Sprintf("%v", e.evalInternal(args[1], env))
		destino := fmt.Sprintf("%v", e.evalInternal(args[2], env))
		cardinalidad := "*..*"
		if len(args) >= 4 {
			cardinalidad = fmt.Sprintf("%v", e.evalInternal(args[3], env))
		}
		relacionId := generarUUID()
		relacion := &RelacionEntidad{
			ID:           relacionId,
			EntidadA:     origen,
			EntidadB:     destino,
			Tipo:         tipo,
			Cardinalidad: cardinalidad,
		}
		relacionesGlobales[relacionId] = relacion
		e.nodo.Auditoria("RELACION_CREADA", fmt.Sprintf("%s: %s -> %s (%s)", tipo, origen, destino, cardinalidad))
		return relacionId
	}))

	e.globalEnv.SetFunction("listar-relaciones", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		resultado := make(LispList, 0)
		for _, rel := range relacionesGlobales {
			relData := map[string]interface{}{
				"id":           rel.ID,
				"tipo":         rel.Tipo,
				"origen":       rel.EntidadA,
				"destino":      rel.EntidadB,
				"cardinalidad": rel.Cardinalidad,
			}
			resultado = append(resultado, relData)
		}
		return resultado
	}))

	e.globalEnv.SetFunction("crear-entidad", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return "error: requiere tipo y atributos"
		}
		tipo := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		atributosVal := e.evalInternal(args[1], env)
		atributos := make(map[string]interface{})
		if m, ok := atributosVal.(map[string]interface{}); ok {
			atributos = m
		}
		id := generarUUID()
		entidad := &EntidadProgramatica{
			ID:        id,
			Tipo:      tipo,
			Atributos: atributos,
			HeredaDe:  "",
			ModuloID:  "editor",
		}
		muEntidades.Lock()
		entidadesGlobales[id] = entidad
		muEntidades.Unlock()
		e.nodo.Auditoria("ENTIDAD_CREADA", fmt.Sprintf("Tipo: %s | ID: %s", tipo, id))
		return id
	}))

	e.globalEnv.SetFunction("listar-entidades", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		resultado := make(LispList, 0)
		muEntidades.RLock()
		defer muEntidades.RUnlock()
		for _, ent := range entidadesGlobales {
			entData := map[string]interface{}{
				"id":        ent.ID,
				"tipo":      ent.Tipo,
				"atributos": ent.Atributos,
				"hereda_de": ent.HeredaDe,
			}
			resultado = append(resultado, entData)
		}
		return resultado
	}))

	e.globalEnv.SetFunction("crear-app-desde-plantilla", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 2 {
			return "error: requiere nombre y tipo"
		}
		nombre := fmt.Sprintf("%v", e.evalInternal(args[0], env))
		tipo := fmt.Sprintf("%v", e.evalInternal(args[1], env))

		agentID := fmt.Sprintf("%s-%d", strings.ReplaceAll(strings.ToLower(nombre), " ", "-"), time.Now().Unix())

		e.nodo.mu.Lock()
		if _, existe := e.nodo.agentes[agentID]; !existe {
			e.nodo.agentes[agentID] = &Agente{
				ID:           agentID,
				RootCID:      "",
				UltimaActual: time.Now().Unix(),
				BalanceUTXO:  1000.0,
			}
		}
		e.nodo.mu.Unlock()

		html := generarHTMLParaPlantilla(nombre, tipo)
		cid, err := e.nodo.GenerarCID([]byte(html))
		if err != nil {
			return fmt.Sprintf("error: %v", err)
		}
		e.nodo.SetAgentRoot(agentID, cid)

		alias := strings.ReplaceAll(strings.ToLower(nombre), " ", "-") + ".negocio.ans"
		e.nodo.nombres[alias] = agentID

		e.nodo.Auditoria("APP_CREADA_DESDE_PLANTILLA", fmt.Sprintf("Nombre: %s | Tipo: %s | URL: /w/%s", nombre, tipo, alias))
		return fmt.Sprintf("✅ App creada: /w/%s", alias)
	}))

	// === FUNCIONES DE UTILIDAD ADICIONALES PARA LLM ===
	e.globalEnv.SetFunction("ternarizar", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return LispList{}
		}
		lst, ok := args[0].(LispList)
		if !ok {
			return "error: se espera una lista"
		}
		result := make(LispList, len(lst))
		for i, v := range lst {
			f := toFloat(v)
			if f < 0.33 {
				result[i] = 0.0
			} else if f < 0.66 {
				result[i] = 1.0
			} else {
				result[i] = 2.0
			}
		}
		return result
	}))

	e.globalEnv.SetFunction("desternarizar", LispFunction(func(args []LispValue, env *LispEnvironment) LispValue {
		if len(args) < 1 {
			return LispList{}
		}
		lst, ok := args[0].(LispList)
		if !ok {
			return "error: se espera una lista"
		}
		result := make(LispList, len(lst))
		for i, v := range lst {
			f := toFloat(v)
			if f == 0 {
				result[i] = 0.0
			} else if f == 1 {
				result[i] = 0.5
			} else {
				result[i] = 1.0
			}
		}
		return result
	}))
}

// =============================================================================
// NODO INFRAESTRUCTURA ALSET - COMPLETA
// =============================================================================

type NodoAlset struct {
	host                 host.Host
	ctx                  context.Context
	agentes              map[string]*Agente
	mu                   sync.RWMutex
	lisp                 *LispEvaluator
	kademlia             *dht.IpfsDHT
	pubsub               *pubsub.PubSub
	topic                *pubsub.Topic
	datastore            datastore.Batching
	blockstore           map[string][]byte
	nombres              map[string]string
	masterPrivKey        crypto.PrivKey
	neuralState          *NeuralState
	pendingInferences    map[string]chan InferenceResponse
	pendingMemoryQueries map[string]chan MemoryResponse
	inferenceMu          sync.RWMutex
	memoryMu             sync.RWMutex
	hebbianMemory        map[string]float64
	startTime            int64
	pulseSubscribers     map[*SSESubscriber]bool
	pulseSubscribersMu   sync.RWMutex
	pulseClients         map[string]*PulseClient
	pulseClientsMu       sync.RWMutex

	// ---- GITHUB PERSISTENCE ----
	github *GitHubPersistence
}

// === MÉTODOS DEL NODO ===

func (n *NodoAlset) Auditoria(accion string, detalle string) {
	type AuditLine struct {
		Timestamp string `json:"ts"`
		Action    string `json:"action"`
		Detail    string `json:"detail"`
		NodeID    string `json:"node_id"`
	}
	line := AuditLine{
		Timestamp: time.Now().Format(time.RFC3339),
		Action:    accion,
		Detail:    detalle,
		NodeID:    n.host.ID().String(),
	}
	data, _ := json.Marshal(line)
	f, _ := os.OpenFile("audit.jsonl", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	defer f.Close()
	f.Write(data)
	f.WriteString("\n")
	f.Sync()
}

func (n *NodoAlset) LoadMasterKey() {
	keyFile := "master_identity.key"
	if _, err := os.Stat(keyFile); os.IsNotExist(err) {
		priv, _, _ := crypto.GenerateKeyPairWithReader(crypto.Ed25519, 2048, rand.Reader)
		raw, _ := crypto.MarshalPrivateKey(priv)
		os.WriteFile(keyFile, raw, 0600)
		n.masterPrivKey = priv
		fmt.Println("🔑 Nueva Clave Maestra generada y guardada.")
	} else {
		raw, _ := os.ReadFile(keyFile)
		priv, _ := crypto.UnmarshalPrivateKey(raw)
		n.masterPrivKey = priv
		fmt.Println("🔑 Clave Maestra institucional cargada correctamente.")
	}
}

func (n *NodoAlset) GenerarCID(data []byte) (string, error) {
	pref := cid.Prefix{Version: 1, Codec: cid.Raw, MhType: multihash.SHA2_256, MhLength: -1}
	c, _ := pref.Sum(data)
	cidStr := c.String()
	n.mu.Lock()
	n.blockstore[cidStr] = data
	n.mu.Unlock()
	_ = os.MkdirAll(BlocksDir, 0755)
	_ = os.WriteFile(filepath.Join(BlocksDir, cidStr), data, 0644)
	return cidStr, nil
}

func (n *NodoAlset) BuscarContenidoPorCID(cidStr string) ([]byte, error) {
	n.mu.RLock()
	data, existe := n.blockstore[cidStr]
	n.mu.RUnlock()
	if existe {
		return data, nil
	}
	if diskData, err := os.ReadFile(filepath.Join(BlocksDir, cidStr)); err == nil {
		n.mu.Lock()
		n.blockstore[cidStr] = diskData
		n.mu.Unlock()
		return diskData, nil
	}
	c, _ := cid.Decode(cidStr)
	ctx, cancel := context.WithTimeout(n.ctx, time.Second*10)
	defer cancel()
	providers := n.kademlia.FindProvidersAsync(ctx, c, 5)
	for p := range providers {
		if p.ID == n.host.ID() {
			continue
		}
		s, err := n.host.NewStream(n.ctx, p.ID, AlsetDataExchangeID)
		if err != nil {
			continue
		}
		s.Write([]byte(cidStr + "\n"))
		res, _ := io.ReadAll(s)
		s.Close()
		if len(res) > 0 {
			n.GenerarCID(res)
			return res, nil
		}
	}
	return nil, fmt.Errorf("no encontrado")
}

func (n *NodoAlset) PersistirLocamente() {
	n.mu.RLock()
	defer n.mu.RUnlock()
	dAg, _ := json.MarshalIndent(n.agentes, "", "  ")
	_ = os.WriteFile("alset_state.json", dAg, 0644)
	dAn, _ := json.MarshalIndent(n.nombres, "", "  ")
	_ = os.WriteFile("alset_names.json", dAn, 0644)
	n.persistirEstadoNeuronal()

	// Guardar en GitHub si está configurado
	if n.github != nil {
		go func() {
			if err := n.PersistirEnGitHub(); err != nil {
				log.Printf("⚠️ Error guardando en GitHub: %v", err)
			}
		}()
	}
}

func (n *NodoAlset) CargarEstado() {
	if n.github != nil {
		if err := n.CargarDesdeGitHub(); err == nil {
			fmt.Println("📂 Estado cargado desde GitHub")
			// También cargar bloques locales que puedan faltar
			files, _ := os.ReadDir(BlocksDir)
			n.mu.Lock()
			for _, f := range files {
				if !f.IsDir() {
					if _, ok := n.blockstore[f.Name()]; !ok {
						if d, err := os.ReadFile(filepath.Join(BlocksDir, f.Name())); err == nil {
							n.blockstore[f.Name()] = d
						}
					}
				}
			}
			n.mu.Unlock()
			return
		}
	}

	if d, err := os.ReadFile("alset_state.json"); err == nil {
		n.mu.Lock()
		_ = json.Unmarshal(d, &n.agentes)
		n.mu.Unlock()
	}
	if d, err := os.ReadFile("alset_names.json"); err == nil {
		n.mu.Lock()
		_ = json.Unmarshal(d, &n.nombres)
		n.mu.Unlock()
	}
	files, _ := os.ReadDir(BlocksDir)
	n.mu.Lock()
	for _, f := range files {
		if !f.IsDir() {
			if d, err := os.ReadFile(filepath.Join(BlocksDir, f.Name())); err == nil {
				n.blockstore[f.Name()] = d
			}
		}
	}
	n.mu.Unlock()
	fmt.Printf("📂 Alset Engine: %d agentes, %d nombres y %d bloques en RAM.\n", len(n.agentes), len(n.nombres), len(n.blockstore))
}

// =============================================================================
// PERSISTENCIA EN GITHUB
// =============================================================================

func (n *NodoAlset) PersistirEnGitHub() error {
	if n.github == nil {
		return nil
	}

	n.mu.RLock()
	defer n.mu.RUnlock()

	// Guardar agentes
	agentesData, _ := json.MarshalIndent(n.agentes, "", "  ")
	if _, err := n.github.Save(agentesData, "alset_state.json"); err != nil {
		return fmt.Errorf("error saving agents: %v", err)
	}

	// Guardar nombres DNS
	nombresData, _ := json.MarshalIndent(n.nombres, "", "  ")
	if _, err := n.github.Save(nombresData, "alset_names.json"); err != nil {
		return fmt.Errorf("error saving names: %v", err)
	}

	// Guardar estado neuronal
	if n.neuralState != nil {
		neuralData, _ := json.MarshalIndent(n.neuralState, "", "  ")
		if _, err := n.github.Save(neuralData, "neural_state.json"); err != nil {
			return fmt.Errorf("error saving neural state: %v", err)
		}
	}

	// Guardar blocks
	blocksData, _ := json.Marshal(n.blockstore)
	if _, err := n.github.Save(blocksData, "blocks.json"); err != nil {
		return fmt.Errorf("error saving blocks: %v", err)
	}

	n.Auditoria("PERSISTENCIA_GITHUB", "Estado guardado exitosamente")
	return nil
}

func (n *NodoAlset) CargarDesdeGitHub() error {
	if n.github == nil {
		return nil
	}

	// Cargar agentes
	if data, err := n.github.Load("alset_state.json"); err == nil && data != nil {
		var agentes map[string]*Agente
		if err := json.Unmarshal(data, &agentes); err == nil {
			n.mu.Lock()
			for k, v := range agentes {
				if existing, ok := n.agentes[k]; !ok || v.UltimaActual > existing.UltimaActual {
					n.agentes[k] = v
				}
			}
			n.mu.Unlock()
		}
	}

	// Cargar nombres DNS
	if data, err := n.github.Load("alset_names.json"); err == nil && data != nil {
		var nombres map[string]string
		if err := json.Unmarshal(data, &nombres); err == nil {
			n.mu.Lock()
			for k, v := range nombres {
				if _, ok := n.nombres[k]; !ok {
					n.nombres[k] = v
				}
			}
			n.mu.Unlock()
		}
	}

	// Cargar estado neuronal
	if data, err := n.github.Load("neural_state.json"); err == nil && data != nil {
		var neural NeuralState
		if err := json.Unmarshal(data, &neural); err == nil {
			n.mu.Lock()
			if n.neuralState == nil {
				n.neuralState = &neural
			} else {
				// Actualizar sinapsis
				for target, syn := range neural.Synapses {
					if existing, ok := n.neuralState.Synapses[target]; !ok || syn.LastUpdated > existing.LastUpdated {
						n.neuralState.Synapses[target] = syn
					}
				}
			}
			n.mu.Unlock()
		}
	}

	// Cargar blocks
	if data, err := n.github.Load("blocks.json"); err == nil && data != nil {
		var blocks map[string][]byte
		if err := json.Unmarshal(data, &blocks); err == nil {
			n.mu.Lock()
			for k, v := range blocks {
				if _, ok := n.blockstore[k]; !ok {
					n.blockstore[k] = v
					os.WriteFile(filepath.Join(BlocksDir, k), v, 0644)
				}
			}
			n.mu.Unlock()
		}
	}

	n.Auditoria("PERSISTENCIA_GITHUB", "Estado cargado exitosamente")
	return nil
}

func (n *NodoAlset) SetAgentRoot(agentID string, rootCID string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if a, ok := n.agentes[agentID]; ok {
		a.RootCID = rootCID
		a.UltimaActual = time.Now().Unix()
	}
}

func (n *NodoAlset) persistirEstadoNeuronal() {
	if n.neuralState == nil {
		return
	}
	n.mu.RLock()
	data, _ := json.MarshalIndent(n.neuralState, "", "  ")
	n.mu.RUnlock()
	_ = os.WriteFile("neural_state.json", data, 0644)
}

func (n *NodoAlset) cargarPesosSinapsis() {
	if data, err := os.ReadFile("neural_state.json"); err == nil {
		var state NeuralState
		if err := json.Unmarshal(data, &state); err == nil {
			n.neuralState = &state
			if n.neuralState.Synapses == nil {
				n.neuralState.Synapses = make(map[string]SynapticWeight)
			}
			fmt.Println("🧠 Estado neuronal cargado desde disco")
		}
	}
	if n.neuralState == nil {
		return
	}
	for target, syn := range n.neuralState.Synapses {
		n.hebbianMemory[target] = syn.Weight
	}
}

func (n *NodoAlset) IpfsAddDirectory(dirPath string) (string, error) {
	files := make(map[string][]byte)
	err := filepath.Walk(dirPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		relPath, _ := filepath.Rel(dirPath, path)
		files[relPath] = data
		return nil
	})
	if err != nil {
		return "", err
	}
	if _, exists := files["index.html"]; !exists {
		indexContent := fmt.Sprintf(`<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
    <title>%s</title>
    <style>
        * { margin: 0; padding: 0; box-sizing: border-box; }
        html, body { width: 100%%; height: 100%%; overflow: hidden; background: #000; }
        #app { width: 100vw; height: 100vh; display: flex; }
    </style>
</head>
<body>
    <div id="app"></div>
    <script type="module" src="./%s.js"></script>
</body>
</html>`, dirPath, filepath.Base(dirPath))
		files["index.html"] = []byte(indexContent)
	}
	jsonData, _ := json.Marshal(files)
	cid, err := n.GenerarCID(jsonData)
	if err != nil {
		return "", err
	}
	fmt.Printf("📁 Directorio subido a IPFS: %s → %s\n", dirPath, cid)
	return cid, nil
}

func (n *NodoAlset) RegisterApp(appName string) (string, error) {
	appPath := filepath.Join("./static/apps", appName)
	if _, err := os.Stat(appPath); os.IsNotExist(err) {
		return "", fmt.Errorf("app no encontrada: %s", appName)
	}
	cid, err := n.IpfsAddDirectory(appPath)
	if err != nil {
		return "", err
	}
	createCmd := fmt.Sprintf(`(crear-agente "%s")`, appName)
	_, err = n.lisp.Eval(createCmd)
	if err != nil {
		return "", err
	}
	var agentID string
	n.mu.RLock()
	for id, agent := range n.agentes {
		if agent.ID == appName {
			agentID = id
			break
		}
	}
	n.mu.RUnlock()
	if agentID == "" {
		return "", fmt.Errorf("no se pudo crear el agente para: %s", appName)
	}
	setRootCmd := fmt.Sprintf(`(set-agent-root "%s" "%s")`, agentID, cid)
	_, err = n.lisp.Eval(setRootCmd)
	if err != nil {
		return "", err
	}
	registerCmd := fmt.Sprintf(`(register-name "%s.app.ans" "%s")`, appName, agentID)
	_, err = n.lisp.Eval(registerCmd)
	if err != nil {
		return "", err
	}
	fmt.Printf("✅ App registrada: %s → %s (CID: %s)\n", appName, agentID, cid)
	return agentID, nil
}

// === MÉTODOS PARA IA DISTRIBUIDA ===

func (n *NodoAlset) puedeProcesarInferencia(input []float64) bool {
	return n.neuralState != nil && n.neuralState.NeuronType == "input"
}

func (n *NodoAlset) seleccionarMejorVecinoParaInferencia(input []float64) string {
	n.mu.RLock()
	defer n.mu.RUnlock()
	if n.neuralState == nil {
		return ""
	}
	var mejorNodo string
	var mayorPeso float64
	for targetID, sinapsis := range n.neuralState.Synapses {
		if sinapsis.Weight > mayorPeso {
			mayorPeso = sinapsis.Weight
			mejorNodo = targetID
		}
	}
	return mejorNodo
}

func (n *NodoAlset) reenviarSolicitudInferencia(req InferenceRequest, destino string) {
	data, _ := json.Marshal(req)
	msg := map[string]string{
		"tipo": "inference_request",
		"data": string(data),
	}
	msgData, _ := json.Marshal(msg)
	n.topic.Publish(n.ctx, msgData)
}

func (n *NodoAlset) buscarEnMemoriaLocal(consulta string) []string {
	n.mu.RLock()
	defer n.mu.RUnlock()
	resultados := []string{}
	for cid, data := range n.blockstore {
		if strings.Contains(string(data), consulta) || strings.Contains(cid, consulta) {
			if len(resultados) < 10 {
				resultados = append(resultados, cid)
			}
		}
	}
	return resultados
}

func (n *NodoAlset) buscarEnMemoriaLocalConContenido(consulta string) []MemoryResponse {
	n.mu.RLock()
	defer n.mu.RUnlock()
	resultados := []MemoryResponse{}
	for cid, data := range n.blockstore {
		if strings.Contains(string(data), consulta) {
			resultados = append(resultados, MemoryResponse{
				Results:       []string{cid},
				Contents:      []string{string(data)},
				ResponderNode: n.host.ID().String(),
			})
			if len(resultados) >= 5 {
				break
			}
		}
	}
	return resultados
}

func (n *NodoAlset) propagarMemoriaDistribuida(data string, cid string) {
	query := MemoryQuery{
		QueryID:    generarUUID(),
		Content:    data,
		OriginNode: n.host.ID().String(),
		TTL:        3,
	}
	msg := map[string]string{
		"tipo":     "memory_distributed",
		"query_id": query.QueryID,
		"content":  data,
		"cid":      cid,
		"origin":   query.OriginNode,
		"ttl":      "3",
	}
	msgData, _ := json.Marshal(msg)
	if n.topic != nil {
		n.topic.Publish(n.ctx, msgData)
	}
	go n.broadcastPulse("memory_distributed", msg)
}

func (n *NodoAlset) manejarMemoriaDistribuida(update map[string]string, origen peer.ID) {
	ttl, _ := strconv.Atoi(update["ttl"])
	if ttl <= 0 {
		return
	}
	cid := update["cid"]
	content := update["content"]
	n.mu.RLock()
	_, existe := n.blockstore[cid]
	n.mu.RUnlock()
	if !existe {
		n.GenerarCID([]byte(content))
		fmt.Printf("📚 Memoria distribuida recibida y almacenada: %s\n", cid)
	}
	if ttl > 1 {
		update["ttl"] = strconv.Itoa(ttl - 1)
		msgData, _ := json.Marshal(update)
		peers := n.host.Network().Peers()
		for _, p := range peers {
			if p != origen && n.topic != nil {
				go n.topic.Publish(n.ctx, msgData)
			}
		}
	}
}

func (n *NodoAlset) buscarMemoriaDistribuida(query string, maxHops int) string {
	queryID := generarUUID()
	responseChan := make(chan MemoryResponse, 10)
	n.memoryMu.Lock()
	n.pendingMemoryQueries[queryID] = responseChan
	n.memoryMu.Unlock()
	defer func() {
		time.Sleep(5 * time.Second)
		n.memoryMu.Lock()
		delete(n.pendingMemoryQueries, queryID)
		n.memoryMu.Unlock()
	}()
	msg := map[string]string{
		"tipo":     "memory_query",
		"query_id": queryID,
		"query":    query,
		"origin":   n.host.ID().String(),
		"ttl":      strconv.Itoa(maxHops),
	}
	msgData, _ := json.Marshal(msg)
	if n.topic != nil {
		n.topic.Publish(n.ctx, msgData)
	}
	select {
	case resp := <-responseChan:
		if len(resp.Contents) > 0 {
			return resp.Contents[0]
		}
		return ""
	case <-time.After(3 * time.Second):
		return ""
	}
}

func (n *NodoAlset) manejarConsultaMemoria(update map[string]string, origen peer.ID) {
	query := update["query"]
	queryID := update["query_id"]
	ttl, _ := strconv.Atoi(update["ttl"])
	resultados := n.buscarEnMemoriaLocalConContenido(query)
	if len(resultados) > 0 {
		resp := MemoryResponse{
			QueryID:       queryID,
			Results:       resultados[0].Results,
			Contents:      resultados[0].Contents,
			ResponderNode: n.host.ID().String(),
		}
		respData, _ := json.Marshal(resp)
		respMsg := map[string]string{
			"tipo": "memory_response",
			"data": string(respData),
		}
		msgData, _ := json.Marshal(respMsg)
		if n.topic != nil {
			n.topic.Publish(n.ctx, msgData)
		}
	} else if ttl > 1 {
		update["ttl"] = strconv.Itoa(ttl - 1)
		msgData, _ := json.Marshal(update)
		peers := n.host.Network().Peers()
		for _, p := range peers {
			if p != origen && n.topic != nil {
				go n.topic.Publish(n.ctx, msgData)
			}
		}
	}
}

func (n *NodoAlset) procesarRespuestaMemoria(update map[string]string) {
	var resp MemoryResponse
	if err := json.Unmarshal([]byte(update["data"]), &resp); err != nil {
		return
	}
	n.memoryMu.RLock()
	ch, exists := n.pendingMemoryQueries[resp.QueryID]
	n.memoryMu.RUnlock()
	if exists {
		select {
		case ch <- resp:
		default:
		}
	}
}

func (n *NodoAlset) propagarSpikeASinapsis(intensidad float64, timestamp int64) {
	n.mu.RLock()
	defer n.mu.RUnlock()
	if n.neuralState == nil {
		return
	}
	for targetID, sinapsis := range n.neuralState.Synapses {
		senalSalida := intensidad * sinapsis.Weight
		spikeMsg := map[string]string{
			"tipo":       "neural_spike",
			"intensidad": fmt.Sprintf("%f", senalSalida),
			"timestamp":  fmt.Sprintf("%d", timestamp),
			"origen":     n.host.ID().String(),
			"target":     targetID,
		}
		data, _ := json.Marshal(spikeMsg)
		if n.topic != nil {
			go n.topic.Publish(n.ctx, data)
		}
		go n.broadcastPulse("neural_spike", spikeMsg)
	}
}

func (n *NodoAlset) procesarSpikeNeuronal(update map[string]string, origen peer.ID) {
	intensidad, _ := strconv.ParseFloat(update["intensidad"], 64)
	timestamp, _ := strconv.ParseInt(update["timestamp"], 10, 64)
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.neuralState == nil {
		return
	}
	ahora := time.Now().UnixNano()
	if n.neuralState.LastSpikeTime > 0 {
		tiempoTranscurrido := float64(ahora - n.neuralState.LastSpikeTime)
		decaimiento := math.Exp(-tiempoTranscurrido * n.neuralState.LeakRate)
		n.neuralState.MembranePotential *= decaimiento
	}
	n.neuralState.MembranePotential += intensidad
	if n.neuralState.MembranePotential >= n.neuralState.SpikeThreshold {
		n.neuralState.LastSpikeTime = ahora
		n.neuralState.MembranePotential = 0
		go n.propagarSpikeASinapsis(intensidad, timestamp)
	}
}

func (n *NodoAlset) manejarInferenciaDistribuida(update map[string]string, origen peer.ID) {
	var req InferenceRequest
	if err := json.Unmarshal([]byte(update["data"]), &req); err != nil {
		return
	}
	if req.TTL <= 0 {
		respuesta := InferenceResponse{
			RequestID:      req.RequestID,
			OutputData:     []float64{-1},
			ProcessingNode: n.host.ID().String(),
			ProcessingTime: time.Now().UnixNano(),
		}
		n.publicarRespuestaInferencia(respuesta)
		return
	}
	req.TTL--
	puedeProcesar := n.puedeProcesarInferencia(req.InputData)
	if puedeProcesar {
		go n.procesarInferenciaLocal(req)
	} else {
		nodoDestino := n.seleccionarMejorVecinoParaInferencia(req.InputData)
		if nodoDestino != "" {
			n.reenviarSolicitudInferencia(req, nodoDestino)
		} else {
			go n.procesarInferenciaLocal(req)
		}
	}
}

func (n *NodoAlset) procesarInferenciaLocal(req InferenceRequest) {
	var output float64 = 0
	for _, val := range req.InputData {
		output += val
	}
	output = 1.0 / (1.0 + math.Exp(-output/float64(len(req.InputData))))
	respuesta := InferenceResponse{
		RequestID:      req.RequestID,
		OutputData:     []float64{output},
		ProcessingNode: n.host.ID().String(),
		ProcessingTime: time.Now().UnixNano(),
	}
	n.publicarRespuestaInferencia(respuesta)
}

func (n *NodoAlset) publicarRespuestaInferencia(respuesta InferenceResponse) {
	data, _ := json.Marshal(respuesta)
	msg := map[string]string{
		"tipo": "inference_response",
		"data": string(data),
	}
	msgData, _ := json.Marshal(msg)
	n.topic.Publish(n.ctx, msgData)
	go n.broadcastPulse("inference_response", msg)
}

func (n *NodoAlset) procesarRespuestaInferencia(update map[string]string) {
	var respuesta InferenceResponse
	if err := json.Unmarshal([]byte(update["data"]), &respuesta); err != nil {
		return
	}
	n.inferenceMu.RLock()
	ch, exists := n.pendingInferences[respuesta.RequestID]
	n.inferenceMu.RUnlock()
	if exists {
		select {
		case ch <- respuesta:
		default:
		}
		go func() {
			time.Sleep(5 * time.Second)
			n.inferenceMu.Lock()
			delete(n.pendingInferences, respuesta.RequestID)
			n.inferenceMu.Unlock()
		}()
	}
}

func (n *NodoAlset) actualizarPesosSinapsis(update map[string]string, origen peer.ID) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.neuralState == nil {
		return
	}
	neuronasPre := strings.Split(update["neuronas_pre"], ",")
	neuronasPost := strings.Split(update["neuronas_post"], ",")
	exito := update["exito"] == "true"
	tasaAprendizaje := 0.01
	if pesoStr, ok := update["peso"]; ok {
		if peso, err := strconv.ParseFloat(pesoStr, 64); err == nil && peso > 0 {
			tasaAprendizaje = peso * 0.01
		}
	}
	for _, pre := range neuronasPre {
		for _, post := range neuronasPost {
			key := pre + "->" + post
			if sinapsis, exists := n.neuralState.Synapses[key]; exists {
				if exito {
					sinapsis.Weight += tasaAprendizaje * (1 - sinapsis.Weight)
					sinapsis.SuccessfulFires++
				} else {
					sinapsis.Weight *= (1 - tasaAprendizaje)
				}
				if sinapsis.Weight > 1 {
					sinapsis.Weight = 1
				}
				if sinapsis.Weight < 0 {
					sinapsis.Weight = 0
				}
				sinapsis.LastUpdated = time.Now().Unix()
				n.neuralState.Synapses[key] = sinapsis
				n.hebbianMemory[key] = sinapsis.Weight
			}
		}
	}
	go n.persistirEstadoNeuronal()
}

func (n *NodoAlset) sincronizarEstadoNeuronal(update map[string]string, origen peer.ID) {
	n.mu.RLock()
	if n.neuralState == nil {
		n.mu.RUnlock()
		return
	}
	n.mu.RUnlock()
	stateJSON, _ := json.Marshal(n.neuralState)
	respuesta := map[string]string{
		"tipo":        "neural_state_sync_response",
		"estado":      string(stateJSON),
		"nodo_origen": n.host.ID().String(),
	}
	data, _ := json.Marshal(respuesta)
	n.topic.Publish(n.ctx, data)
	go n.broadcastPulse("neural_state_sync", respuesta)
}

// === MÉTODOS DE NETWORKING & GOSSIP SYNC ===

func (n *NodoAlset) handleDataExchange(s network.Stream) {
	defer s.Close()
	scanner := bufio.NewScanner(s)
	if scanner.Scan() {
		cidReq := scanner.Text()
		n.mu.RLock()
		data, ok := n.blockstore[cidReq]
		n.mu.RUnlock()
		if ok {
			s.Write(data)
		}
	}
}

func (n *NodoAlset) AnunciarNuevoBloque(cidStr string) {
	update := map[string]string{"tipo": "new_block", "cid": cidStr}
	data, _ := json.Marshal(update)
	n.topic.Publish(n.ctx, data)
	// Emitir por pulso
	go func() {
		n.mu.RLock()
		blockData, exists := n.blockstore[cidStr]
		n.mu.RUnlock()
		if exists {
			b64 := base64.StdEncoding.EncodeToString(blockData)
			n.broadcastPulse("new_block", map[string]interface{}{
				"cid":  cidStr,
				"data": b64,
			})
		} else {
			n.broadcastPulse("new_block", map[string]interface{}{
				"cid": cidStr,
			})
		}
	}()
}

func (n *NodoAlset) SolicitarBloqueAPar(cidStr string, p peer.ID) {
	s, err := n.host.NewStream(n.ctx, p, AlsetDataExchangeID)
	if err != nil {
		return
	}
	defer s.Close()
	s.Write([]byte(cidStr + "\n"))
	data, _ := io.ReadAll(s)
	if len(data) > 0 {
		n.GenerarCID(data)
		var remAg map[string]*Agente
		if err := json.Unmarshal(data, &remAg); err == nil && len(remAg) > 0 {
			n.mu.Lock()
			for k, v := range remAg {
				n.agentes[k] = v
			}
			n.mu.Unlock()
			n.PersistirLocamente()
		}
	}
}

// =============================================================================
// SISTEMA DE PULSOS (SSE)
// =============================================================================

func (n *NodoAlset) broadcastPulse(eventType string, data interface{}) {
	payload, _ := json.Marshal(data)
	msg := fmt.Sprintf("event: %s\ndata: %s\n\n", eventType, string(payload))

	n.pulseSubscribersMu.RLock()
	defer n.pulseSubscribersMu.RUnlock()
	for sub := range n.pulseSubscribers {
		select {
		case sub.ch <- msg:
		default:
		}
	}
}

func (n *NodoAlset) startPulseClients() {
	// Los nodos locales se suscriben al servidor de Render
	serverURL := "https://prismatec.onrender.com/api/pulse"
	go n.runPulseClient(serverURL)
	fmt.Printf("⚡ Cliente de pulsos conectado a %s\n", serverURL)
}

func (n *NodoAlset) runPulseClient(url string) {
	n.pulseClientsMu.Lock()
	if _, exists := n.pulseClients[url]; exists {
		n.pulseClientsMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	client := &PulseClient{
		url:       url,
		ctx:       ctx,
		cancel:    cancel,
		reconnect: make(chan bool, 1),
	}
	n.pulseClients[url] = client
	n.pulseClientsMu.Unlock()

	defer func() {
		n.pulseClientsMu.Lock()
		delete(n.pulseClients, url)
		n.pulseClientsMu.Unlock()
		cancel()
	}()

	for {
		select {
		case <-ctx.Done():
			return
		default:
			err := n.connectAndListen(client)
			if err != nil {
				log.Printf("Pulse client %s: %v, reconectando en 5s", url, err)
				time.Sleep(5 * time.Second)
			}
		}
	}
}

func (n *NodoAlset) connectAndListen(client *PulseClient) error {
	req, err := http.NewRequestWithContext(client.ctx, "GET", client.url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return fmt.Errorf("status: %s", resp.Status)
	}

	client.connected = true
	defer func() { client.connected = false }()

	reader := bufio.NewReader(resp.Body)
	var eventType string
	var dataBuffer strings.Builder

	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return err
		}
		line = strings.TrimSpace(line)
		if line == "" {
			if dataBuffer.Len() > 0 {
				n.processPulseEvent(eventType, dataBuffer.String())
				dataBuffer.Reset()
			}
			continue
		}
		if strings.HasPrefix(line, "event: ") {
			eventType = strings.TrimPrefix(line, "event: ")
		} else if strings.HasPrefix(line, "data: ") {
			dataBuffer.WriteString(strings.TrimPrefix(line, "data: "))
		} else {
			dataBuffer.WriteString(line)
		}
	}
}

func (n *NodoAlset) processPulseEvent(eventType string, data string) {
	var payload map[string]interface{}
	if err := json.Unmarshal([]byte(data), &payload); err != nil {
		return
	}

	switch eventType {
	case "agent_created":
		id, _ := payload["id"].(string)
		if id == "" {
			return
		}
		n.mu.Lock()
		if _, exists := n.agentes[id]; !exists {
			n.agentes[id] = &Agente{
				ID:           id,
				RootCID:      "",
				UltimaActual: time.Now().Unix(),
				BalanceUTXO:  1000.0,
			}
			n.mu.Unlock()
			log.Printf("📥 Agente %s recibido por pulso", id)
			n.PersistirLocamente()
		} else {
			n.mu.Unlock()
		}

	case "root_updated":
		id, _ := payload["id"].(string)
		root, _ := payload["root"].(string)
		if id == "" {
			return
		}
		n.mu.Lock()
		if a, exists := n.agentes[id]; exists {
			a.RootCID = root
			a.UltimaActual = time.Now().Unix()
			n.mu.Unlock()
			log.Printf("📥 Root actualizado para %s -> %s", id, root)
			n.PersistirLocamente()
		} else {
			n.mu.Unlock()
		}

	case "dns_registered":
		alias, _ := payload["alias"].(string)
		agent, _ := payload["agent"].(string)
		if alias == "" || agent == "" {
			return
		}
		n.mu.Lock()
		n.nombres[alias] = agent
		n.mu.Unlock()
		log.Printf("📥 DNS %s -> %s recibido por pulso", alias, agent)
		n.PersistirLocamente()

	case "new_block":
		cid, _ := payload["cid"].(string)
		if cid == "" {
			return
		}
		n.mu.RLock()
		_, exists := n.blockstore[cid]
		n.mu.RUnlock()
		if exists {
			return
		}
		dataB64, _ := payload["data"].(string)
		if dataB64 != "" {
			blockData, err := base64.StdEncoding.DecodeString(dataB64)
			if err == nil {
				n.mu.Lock()
				n.blockstore[cid] = blockData
				n.mu.Unlock()
				os.WriteFile(filepath.Join(BlocksDir, cid), blockData, 0644)
				log.Printf("📦 Bloque %s recibido por pulso (%d bytes)", cid, len(blockData))
				return
			}
		}
		go n.SolicitarBloqueAPar(cid, peer.ID(""))

	case "synaptic_update":
		go n.actualizarPesosSinapsis(convertMapToStringMap(payload), peer.ID("pulse"))

	case "neural_spike":
		go n.procesarSpikeNeuronal(convertMapToStringMap(payload), peer.ID("pulse"))

	case "neural_state_sync":
		go n.sincronizarEstadoNeuronal(convertMapToStringMap(payload), peer.ID("pulse"))

	case "memory_distributed":
		go n.manejarMemoriaDistribuida(convertMapToStringMap(payload), peer.ID("pulse"))

	case "inference_response":
		respData, _ := payload["data"].(string)
		if respData != "" {
			go n.procesarRespuestaInferencia(map[string]string{"data": respData})
		}

	default:
		// Ignorar otros eventos
	}
}

func convertMapToStringMap(m map[string]interface{}) map[string]string {
	res := make(map[string]string)
	for k, v := range m {
		res[k] = fmt.Sprintf("%v", v)
	}
	return res
}

func (n *NodoAlset) EscucharGossip() {
	sub, _ := n.topic.Subscribe()
	for {
		msg, err := sub.Next(n.ctx)
		if err != nil {
			return
		}
		if msg.ReceivedFrom == n.host.ID() {
			continue
		}
		var update map[string]string
		if err := json.Unmarshal(msg.Data, &update); err == nil {
			switch update["tipo"] {
			case "dns_update":
				n.mu.Lock()
				n.nombres[update["alias"]] = update["agent_id"]
				n.mu.Unlock()
				n.PersistirLocamente()
			case "new_block":
				n.mu.RLock()
				_, existe := n.blockstore[update["cid"]]
				n.mu.RUnlock()
				if !existe {
					go n.SolicitarBloqueAPar(update["cid"], msg.ReceivedFrom)
				}
			case "neural_spike":
				go n.procesarSpikeNeuronal(update, msg.ReceivedFrom)
			case "inference_request":
				go n.manejarInferenciaDistribuida(update, msg.ReceivedFrom)
			case "inference_response":
				go n.procesarRespuestaInferencia(update)
			case "synaptic_update":
				go n.actualizarPesosSinapsis(update, msg.ReceivedFrom)
			case "memory_query":
				go n.manejarConsultaMemoria(update, msg.ReceivedFrom)
			case "memory_response":
				go n.procesarRespuestaMemoria(update)
			case "memory_distributed":
				go n.manejarMemoriaDistribuida(update, msg.ReceivedFrom)
			case "neural_state_sync":
				go n.sincronizarEstadoNeuronal(update, msg.ReceivedFrom)
			}
		}
	}
}

func (n *NodoAlset) SincronizarConPares() {
	n.mu.RLock()
	data, _ := json.Marshal(n.agentes)
	n.mu.RUnlock()
	cidStr, _ := n.GenerarCID(data)
	update := map[string]string{
		"tipo": "new_block",
		"cid":  cidStr,
	}
	msgBytes, _ := json.Marshal(update)
	n.topic.Publish(n.ctx, msgBytes)
}

func (n *NodoAlset) DifundirActualizacionDNS(alias string, agentID string) {
	update := map[string]string{"tipo": "dns_update", "alias": alias, "agent_id": agentID}
	data, _ := json.Marshal(update)
	n.topic.Publish(n.ctx, data)
	go n.broadcastPulse("dns_registered", map[string]interface{}{
		"alias": alias,
		"agent": agentID,
		"time":  time.Now().Unix(),
	})
}

// === HANDLERS DE MODULOS, ENTIDADES Y SEGURIDAD ===

func (n *NodoAlset) crearModulo(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Nombre    string                 `json:"nombre"`
		Rol       string                 `json:"rol"`
		Atributos map[string]interface{} `json:"atributos"`
		Owner     string                 `json:"owner"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "JSON inválido", 400)
		return
	}
	id := generarUUID()
	modulo := &Modulo{
		ID:         id,
		Nombre:     req.Nombre,
		Rol:        req.Rol,
		Atributos:  req.Atributos,
		Relaciones: []string{},
		Owner:      req.Owner,
		CreatedAt:  time.Now().Unix(),
	}
	muModulos.Lock()
	modulosGlobales[id] = modulo
	muModulos.Unlock()
	n.Auditoria("MODULO_CREADO", fmt.Sprintf("ID: %s | Nombre: %s", id, req.Nombre))
	json.NewEncoder(w).Encode(modulo)
}

func (n *NodoAlset) listarModulos(w http.ResponseWriter, r *http.Request) {
	muModulos.RLock()
	defer muModulos.RUnlock()
	lista := make([]*Modulo, 0, len(modulosGlobales))
	for _, m := range modulosGlobales {
		lista = append(lista, m)
	}
	json.NewEncoder(w).Encode(lista)
}

func (n *NodoAlset) obtenerModulo(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/modulos/")
	muModulos.RLock()
	modulo, exists := modulosGlobales[id]
	muModulos.RUnlock()
	if !exists {
		http.Error(w, "Módulo no encontrado", 404)
		return
	}
	json.NewEncoder(w).Encode(modulo)
}

func (n *NodoAlset) actualizarModulo(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/modulos/")
	var updates map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&updates); err != nil {
		http.Error(w, "JSON inválido", 400)
		return
	}
	muModulos.Lock()
	defer muModulos.Unlock()
	modulo, exists := modulosGlobales[id]
	if !exists {
		http.Error(w, "Módulo no encontrado", 404)
		return
	}
	if nombre, ok := updates["nombre"]; ok {
		modulo.Nombre = nombre.(string)
	}
	if rol, ok := updates["rol"]; ok {
		modulo.Rol = rol.(string)
	}
	if atributos, ok := updates["atributos"]; ok {
		modulo.Atributos = atributos.(map[string]interface{})
	}
	json.NewEncoder(w).Encode(modulo)
}

func (n *NodoAlset) eliminarModulo(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/modulos/")
	muModulos.Lock()
	delete(modulosGlobales, id)
	muModulos.Unlock()
	n.Auditoria("MODULO_ELIMINADO", id)
	json.NewEncoder(w).Encode(map[string]string{"status": "deleted"})
}

func (n *NodoAlset) crearEntidad(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Tipo      string                 `json:"tipo"`
		Atributos map[string]interface{} `json:"atributos"`
		HeredaDe  string                 `json:"hereda_de"`
		ModuloID  string                 `json:"modulo_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "JSON inválido", 400)
		return
	}
	atributosFinales := make(map[string]interface{})
	if req.HeredaDe != "" {
		muEntidades.RLock()
		if padre, exists := entidadesGlobales[req.HeredaDe]; exists {
			for k, v := range padre.Atributos {
				atributosFinales[k] = v
			}
		}
		muEntidades.RUnlock()
	}
	for k, v := range req.Atributos {
		atributosFinales[k] = v
	}
	id := generarUUID()
	entidad := &EntidadProgramatica{
		ID:        id,
		Tipo:      req.Tipo,
		Atributos: atributosFinales,
		HeredaDe:  req.HeredaDe,
		ModuloID:  req.ModuloID,
	}
	muEntidades.Lock()
	entidadesGlobales[id] = entidad
	muEntidades.Unlock()
	n.Auditoria("ENTIDAD_CREADA", fmt.Sprintf("Tipo: %s | ID: %s", req.Tipo, id))
	json.NewEncoder(w).Encode(entidad)
}

func (n *NodoAlset) listarEntidades(w http.ResponseWriter, r *http.Request) {
	muEntidades.RLock()
	defer muEntidades.RUnlock()
	lista := make([]*EntidadProgramatica, 0, len(entidadesGlobales))
	for _, e := range entidadesGlobales {
		lista = append(lista, e)
	}
	json.NewEncoder(w).Encode(lista)
}

func (n *NodoAlset) obtenerEntidad(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/entidades/")
	muEntidades.RLock()
	entidad, exists := entidadesGlobales[id]
	muEntidades.RUnlock()
	if !exists {
		http.Error(w, "Entidad no encontrada", 404)
		return
	}
	json.NewEncoder(w).Encode(entidad)
}

func (n *NodoAlset) crearRelacion(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EntidadA     string `json:"entidad_a"`
		EntidadB     string `json:"entidad_b"`
		Tipo         string `json:"tipo"`
		Cardinalidad string `json:"cardinalidad"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "JSON inválido", 400)
		return
	}
	id := generarUUID()
	relacion := &RelacionEntidad{
		ID:           id,
		EntidadA:     req.EntidadA,
		EntidadB:     req.EntidadB,
		Tipo:         req.Tipo,
		Cardinalidad: req.Cardinalidad,
	}
	relacionesGlobales[id] = relacion
	json.NewEncoder(w).Encode(relacion)
}

func (n *NodoAlset) listarRelaciones(w http.ResponseWriter, r *http.Request) {
	lista := make([]*RelacionEntidad, 0, len(relacionesGlobales))
	for _, rel := range relacionesGlobales {
		lista = append(lista, rel)
	}
	json.NewEncoder(w).Encode(lista)
}

func (n *NodoAlset) obtenerRelacionesDeEntidad(w http.ResponseWriter, r *http.Request) {
	entidadID := strings.TrimPrefix(r.URL.Path, "/api/entidades/")
	entidadID = strings.TrimSuffix(entidadID, "/relaciones")
	var resultado []*RelacionEntidad
	for _, rel := range relacionesGlobales {
		if rel.EntidadA == entidadID || rel.EntidadB == entidadID {
			resultado = append(resultado, rel)
		}
	}
	json.NewEncoder(w).Encode(resultado)
}

func (n *NodoAlset) generarTokenAlset(agentID string, roles []string, duracionHoras int) (*TokenAlset, error) {
	agente, exists := n.agentes[agentID]
	if !exists {
		return nil, fmt.Errorf("agente no encontrado")
	}
	tokenID := generarUUID()
	expiresAt := time.Now().Add(time.Duration(duracionHoras) * time.Hour).Unix()
	payload := fmt.Sprintf("%s|%s|%d|%s", tokenID, agentID, expiresAt, strings.Join(roles, ","))
	signature := hex.EncodeToString([]byte(payload + n.host.ID().String()))[:64]
	token := &TokenAlset{
		Token:     tokenID,
		AgentID:   agentID,
		RootCID:   agente.RootCID,
		ExpiresAt: expiresAt,
		Roles:     roles,
		Permisos:  n.rolesAPermisos(roles),
		Signature: signature,
	}
	muTokens.Lock()
	tokensActivos[tokenID] = token
	muTokens.Unlock()
	return token, nil
}

func (n *NodoAlset) rolesAPermisos(roles []string) []string {
	permisosMap := make(map[string]bool)
	for _, rol := range roles {
		switch rol {
		case "admin":
			permisosMap["*"] = true
		case "editor":
			permisosMap["modulo:crear"] = true
			permisosMap["modulo:editar"] = true
			permisosMap["entidad:crear"] = true
			permisosMap["entidad:editar"] = true
		case "viewer":
			permisosMap["modulo:ver"] = true
			permisosMap["entidad:ver"] = true
		case "cliente":
			permisosMap["producto:ver"] = true
			permisosMap["compra:crear"] = true
		case "vendedor":
			permisosMap["producto:crear"] = true
			permisosMap["producto:editar"] = true
			permisosMap["venta:ver"] = true
		}
	}
	var permisos []string
	for p := range permisosMap {
		permisos = append(permisos, p)
	}
	return permisos
}

func (n *NodoAlset) validarToken(tokenString string) (*TokenAlset, error) {
	muTokens.RLock()
	token, exists := tokensActivos[tokenString]
	muTokens.RUnlock()
	if !exists {
		return nil, fmt.Errorf("token inválido")
	}
	if time.Now().Unix() > token.ExpiresAt {
		muTokens.Lock()
		delete(tokensActivos, tokenString)
		muTokens.Unlock()
		return nil, fmt.Errorf("token expirado")
	}
	payload := fmt.Sprintf("%s|%s|%d|%s", token.Token, token.AgentID, token.ExpiresAt, strings.Join(token.Roles, ","))
	expectedSig := hex.EncodeToString([]byte(payload + n.host.ID().String()))[:64]
	if token.Signature != expectedSig {
		return nil, fmt.Errorf("firma inválida")
	}
	return token, nil
}

func (n *NodoAlset) verificarPermiso(token *TokenAlset, permisoRequerido string) bool {
	if token == nil {
		return false
	}
	for _, p := range token.Permisos {
		if p == "*" || p == permisoRequerido {
			return true
		}
	}
	return false
}

func (n *NodoAlset) asignarRol(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AgentID string   `json:"agent_id"`
		Roles   []string `json:"roles"`
		Modulos []string `json:"modulos"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "JSON inválido", 400)
		return
	}
	if _, exists := n.agentes[req.AgentID]; !exists {
		http.Error(w, "Agente no encontrado", 404)
		return
	}
	usuarioRoles := &UsuarioRoles{
		AgentID: req.AgentID,
		Roles:   req.Roles,
		Modulos: req.Modulos,
	}
	rolesData, _ := json.Marshal(usuarioRoles)
	cid, _ := n.GenerarCID(rolesData)
	rolesGlobales[req.AgentID] = req.Roles
	n.Auditoria("ROL_ASIGNADO", fmt.Sprintf("Agente: %s | Roles: %v", req.AgentID, req.Roles))
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status": "ok",
		"cid":    cid,
	})
}

func (n *NodoAlset) obtenerRoles(w http.ResponseWriter, r *http.Request) {
	agentID := strings.TrimPrefix(r.URL.Path, "/api/roles/")
	roles, exists := rolesGlobales[agentID]
	if !exists {
		json.NewEncoder(w).Encode([]string{})
		return
	}
	json.NewEncoder(w).Encode(roles)
}

func (n *NodoAlset) crearTokenEndpoint(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AgentID       string   `json:"agent_id"`
		Roles         []string `json:"roles"`
		DuracionHoras int      `json:"duracion_horas"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "JSON inválido", 400)
		return
	}
	duracion := req.DuracionHoras
	if duracion <= 0 {
		duracion = 24
	}
	token, err := n.generarTokenAlset(req.AgentID, req.Roles, duracion)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	json.NewEncoder(w).Encode(token)
}

func (n *NodoAlset) validarTokenEndpoint(w http.ResponseWriter, r *http.Request) {
	tokenStr := r.URL.Query().Get("token")
	if tokenStr == "" {
		http.Error(w, "Token requerido", 400)
		return
	}
	token, err := n.validarToken(tokenStr)
	if err != nil {
		http.Error(w, err.Error(), 401)
		return
	}
	json.NewEncoder(w).Encode(token)
}

func (n *NodoAlset) revocarTokenEndpoint(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "JSON inválido", 400)
		return
	}
	muTokens.Lock()
	delete(tokensActivos, req.Token)
	muTokens.Unlock()
	json.NewEncoder(w).Encode(map[string]string{"status": "revocado"})
}

// === MODULO DE PROOF OF HUMANITY ===

func (n *NodoAlset) handlePoHEvent(w http.ResponseWriter, r *http.Request) {
	var event PoHEvent
	if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
		http.Error(w, "Invalid event data", 400)
		return
	}
	globalPoH.Lock()
	if globalPoH.sessionID == "" {
		globalPoH.sessionID = hex.EncodeToString([]byte(time.Now().String()))[:16]
	}
	event.Timestamp = time.Now().Unix()
	globalPoH.events = append(globalPoH.events, event)
	globalPoH.Unlock()
	json.NewEncoder(w).Encode(map[string]string{"status": "event_received"})
}

func (n *NodoAlset) handlePoHProof(w http.ResponseWriter, r *http.Request) {
	globalPoH.Lock()
	defer globalPoH.Unlock()
	if len(globalPoH.events) == 0 {
		http.Error(w, "No events collected", 400)
		return
	}
	var eventsData []byte
	for _, ev := range globalPoH.events {
		evData, _ := json.Marshal(ev)
		eventsData = append(eventsData, evData...)
	}
	hash := make([]byte, 32)
	copy(hash, eventsData[:32])
	proof := HumanityProof{
		SessionID: globalPoH.sessionID,
		Events:    globalPoH.events,
		FinalSig:  hex.EncodeToString(hash),
	}
	proofBytes, _ := json.Marshal(proof)
	proofCID, _ := n.GenerarCID(proofBytes)
	globalPoH.events = []PoHEvent{}
	json.NewEncoder(w).Encode(map[string]interface{}{
		"proof_cid": proofCID,
		"session":   proof.SessionID,
		"events":    len(proof.Events),
	})
}

// === SERVIDOR HTTP COMPLETO ===

func (n *NodoAlset) startHTTPServer(port string) {
	mux := http.NewServeMux()
	staticDir := "./static"
	if _, err := os.Stat(staticDir); os.IsNotExist(err) {
		os.Mkdir(staticDir, 0755)
	}

	// Página principal
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.ServeFile(w, r, filepath.Join(staticDir, "index.html"))
			return
		}
		http.FileServer(http.Dir(staticDir)).ServeHTTP(w, r)
	})

	// Apps web
	mux.HandleFunc("/w/", func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(r.URL.Path, "/")
		if len(parts) < 3 {
			http.Error(w, "Not found", 404)
			return
		}
		alias := strings.TrimSuffix(parts[2], ".app.ans")
		appPath := filepath.Join(staticDir, "apps", alias, "index.html")
		if _, err := os.Stat(appPath); err == nil {
			http.ServeFile(w, r, appPath)
			return
		}
		n.mu.RLock()
		targetID, ok := n.nombres[alias+".app.ans"]
		if !ok {
			targetID = alias
		}
		agente, ok := n.agentes[targetID]
		n.mu.RUnlock()
		if !ok || agente.RootCID == "" {
			http.Error(w, "App no encontrada: "+alias, 404)
			return
		}
		data, err := n.BuscarContenidoPorCID(agente.RootCID)
		if err != nil {
			http.Error(w, "Error cargando contenido", 500)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write(data)
	})

	mux.HandleFunc("/apps/", func(w http.ResponseWriter, r *http.Request) {
		filePath := strings.TrimPrefix(r.URL.Path, "/apps/")
		fullPath := filepath.Join(staticDir, "apps", filePath)
		if _, err := os.Stat(fullPath); err == nil {
			ext := filepath.Ext(fullPath)
			switch ext {
			case ".js":
				w.Header().Set("Content-Type", "application/javascript")
			case ".css":
				w.Header().Set("Content-Type", "text/css")
			case ".html":
				w.Header().Set("Content-Type", "text/html")
			case ".json":
				w.Header().Set("Content-Type", "application/json")
			default:
				w.Header().Set("Content-Type", "application/octet-stream")
			}
			http.ServeFile(w, r, fullPath)
			return
		}
		http.Error(w, "Archivo no encontrado", 404)
	})

	// === PULSO SSE ===
	mux.HandleFunc("/api/pulse", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("Access-Control-Allow-Origin", "*")

		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "SSE not supported", 500)
			return
		}

		ctx, cancel := context.WithCancel(r.Context())
		sub := &SSESubscriber{
			ch:     make(chan string, 10),
			ctx:    ctx,
			cancel: cancel,
		}

		n.pulseSubscribersMu.Lock()
		n.pulseSubscribers[sub] = true
		n.pulseSubscribersMu.Unlock()

		defer func() {
			n.pulseSubscribersMu.Lock()
			delete(n.pulseSubscribers, sub)
			n.pulseSubscribersMu.Unlock()
			close(sub.ch)
			cancel()
		}()

		// Enviar estado inicial
		state := map[string]interface{}{
			"node_id": n.host.ID().String(),
			"agents":  len(n.agentes),
			"blocks":  len(n.blockstore),
			"time":    time.Now().Unix(),
		}
		stateJSON, _ := json.Marshal(state)
		fmt.Fprintf(w, "event: connected\ndata: %s\n\n", stateJSON)
		flusher.Flush()

		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()

		for {
			select {
			case msg := <-sub.ch:
				fmt.Fprint(w, msg)
				flusher.Flush()
			case <-ticker.C:
				fmt.Fprintf(w, "event: ping\ndata: {}\n\n")
				flusher.Flush()
			case <-ctx.Done():
				return
			}
		}
	})

	// =============================================================================
	// ENDPOINTS DE GITHUB SYNC
	// =============================================================================

	// Guardar estado en GitHub
	mux.HandleFunc("/api/sync/github/save", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Method not allowed", 405)
			return
		}
		if n.github == nil {
			http.Error(w, "GitHub persistence not configured", 400)
			return
		}

		n.mu.RLock()
		agentsCount := len(n.agentes)
		blocksCount := len(n.blockstore)
		n.mu.RUnlock()

		if err := n.PersistirEnGitHub(); err != nil {
			http.Error(w, "Error saving to GitHub: "+err.Error(), 500)
			return
		}

		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":  "saved",
			"agents":  agentsCount,
			"blocks":  blocksCount,
			"message": "Estado guardado en GitHub correctamente",
		})
	})

	// Cargar estado desde GitHub
	mux.HandleFunc("/api/sync/github/load", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Method not allowed", 405)
			return
		}
		if n.github == nil {
			http.Error(w, "GitHub persistence not configured", 400)
			return
		}

		if err := n.CargarDesdeGitHub(); err != nil {
			http.Error(w, "Error loading from GitHub: "+err.Error(), 500)
			return
		}

		n.mu.RLock()
		agentsCount := len(n.agentes)
		blocksCount := len(n.blockstore)
		n.mu.RUnlock()

		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":  "loaded",
			"agents":  agentsCount,
			"blocks":  blocksCount,
			"message": "Estado cargado desde GitHub correctamente",
		})
	})

	// Sincronización completa (guardar + cargar)
	mux.HandleFunc("/api/sync/github", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Method not allowed", 405)
			return
		}
		if n.github == nil {
			http.Error(w, "GitHub persistence not configured", 400)
			return
		}

		// Primero cargar
		if err := n.CargarDesdeGitHub(); err != nil {
			http.Error(w, "Error loading from GitHub: "+err.Error(), 500)
			return
		}

		// Luego guardar
		if err := n.PersistirEnGitHub(); err != nil {
			http.Error(w, "Error saving to GitHub: "+err.Error(), 500)
			return
		}

		n.mu.RLock()
		agentsCount := len(n.agentes)
		blocksCount := len(n.blockstore)
		n.mu.RUnlock()

		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":  "synced",
			"agents":  agentsCount,
			"blocks":  blocksCount,
			"message": "Sincronización con GitHub completada",
		})
	})

	// Verificar estado de GitHub
	mux.HandleFunc("/api/sync/github/status", func(w http.ResponseWriter, r *http.Request) {
		if n.github == nil {
			json.NewEncoder(w).Encode(map[string]interface{}{
				"configured": false,
				"message":    "GitHub persistence not configured",
			})
			return
		}

		n.mu.RLock()
		agentsCount := len(n.agentes)
		blocksCount := len(n.blockstore)
		n.mu.RUnlock()

		json.NewEncoder(w).Encode(map[string]interface{}{
			"configured":  true,
			"owner":       n.github.Owner,
			"repo":        n.github.Repo,
			"path":        n.github.Path,
			"agents":      agentsCount,
			"blocks":      blocksCount,
			"branch":      n.github.Branch,
			"last_commit": n.github.commitSHA,
		})
	})

	// === API ENDPOINTS ===
	// IPFS
	mux.HandleFunc("/api/ipfs/list", func(w http.ResponseWriter, r *http.Request) {
		n.mu.RLock()
		defer n.mu.RUnlock()
		blocks := make([]BlockInfo, 0, len(n.blockstore))
		for cid, data := range n.blockstore {
			preview := string(data)
			if len(preview) > 100 {
				preview = preview[:100] + "..."
			}
			blocks = append(blocks, BlockInfo{
				CID:     cid,
				Size:    len(data),
				Preview: preview,
			})
		}
		json.NewEncoder(w).Encode(blocks)
	})

	mux.HandleFunc("/api/ipfs/add", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		cidStr, _ := n.GenerarCID(body)
		n.AnunciarNuevoBloque(cidStr)
		json.NewEncoder(w).Encode(map[string]string{"cid": cidStr})
	})

	mux.HandleFunc("/api/ipfs/fetch", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Método no permitido", 405)
			return
		}
		var req struct {
			CID string `json:"cid"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "JSON inválido", 400)
			return
		}
		data, err := n.BuscarContenidoPorCID(req.CID)
		if err != nil {
			http.Error(w, "No encontrado", 404)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"cid":  req.CID,
			"data": string(data),
			"size": len(data),
		})
	})

	mux.HandleFunc("/api/ipfs/delete", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" && r.Method != "DELETE" {
			http.Error(w, "Método no permitido", 405)
			return
		}
		var req struct {
			CID string `json:"cid"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "JSON inválido", 400)
			return
		}
		if req.CID == "" {
			http.Error(w, "CID requerido", 400)
			return
		}
		n.mu.Lock()
		defer n.mu.Unlock()
		if _, exists := n.blockstore[req.CID]; exists {
			delete(n.blockstore, req.CID)
			diskPath := filepath.Join(BlocksDir, req.CID)
			if err := os.Remove(diskPath); err != nil && !os.IsNotExist(err) {
				fmt.Printf("⚠️ No se pudo eliminar archivo de disco: %v\n", err)
			}
			n.Auditoria("IPFS_BLOQUE_ELIMINADO", fmt.Sprintf("CID: %s", req.CID))
			json.NewEncoder(w).Encode(map[string]interface{}{
				"status": "deleted",
				"cid":    req.CID,
			})
		} else {
			http.Error(w, "Bloque no encontrado", 404)
		}
	})

	mux.HandleFunc("/api/ipfs/clear", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" && r.Method != "DELETE" {
			http.Error(w, "Método no permitido", 405)
			return
		}
		var req struct {
			Confirm string `json:"confirm"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		if req.Confirm != "YES" {
			http.Error(w, "Confirmación requerida: 'confirm': 'YES'", 400)
			return
		}
		n.mu.Lock()
		defer n.mu.Unlock()
		count := len(n.blockstore)
		n.blockstore = make(map[string][]byte)
		if err := os.RemoveAll(BlocksDir); err != nil {
			fmt.Printf("⚠️ Error limpiando directorio: %v\n", err)
		}
		os.MkdirAll(BlocksDir, 0755)
		n.Auditoria("IPFS_BLOCKSTORE_LIMPIADA", fmt.Sprintf("Bloques eliminados: %d", count))
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":         "cleared",
			"blocks_deleted": count,
		})
	})

	// Agentes
	mux.HandleFunc("/api/agentes/", func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api/agentes/")
		if strings.HasSuffix(path, "/root") {
			id := strings.TrimSuffix(path, "/root")
			n.mu.RLock()
			agent, exists := n.agentes[id]
			n.mu.RUnlock()
			if !exists {
				http.Error(w, "Agente no encontrado", 404)
				return
			}
			json.NewEncoder(w).Encode(map[string]interface{}{
				"agent_id":   id,
				"root_cid":   agent.RootCID,
				"updated_at": agent.UltimaActual,
			})
			return
		}
		n.mu.RLock()
		defer n.mu.RUnlock()
		json.NewEncoder(w).Encode(n.agentes)
	})

	mux.HandleFunc("/api/crear-agente", func(w http.ResponseWriter, r *http.Request) {
		pub, _, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			http.Error(w, "Error generando llave", 500)
			return
		}
		id := hex.EncodeToString(pub[:8])
		balanceInicial := 0.0
		nuevoAgente := &Agente{
			ID:           id,
			BalanceUTXO:  balanceInicial,
			UltimaActual: time.Now().Unix(),
		}
		n.mu.Lock()
		n.agentes[id] = nuevoAgente
		n.mu.Unlock()
		n.Auditoria("AGENTE_REGISTRADO_HTTP", fmt.Sprintf("ID: %s | InitBalance: %f", id, balanceInicial))
		n.PersistirLocamente()
		go n.SincronizarConPares()
		go n.broadcastPulse("agent_created", map[string]interface{}{
			"id":   id,
			"root": "",
			"time": time.Now().Unix(),
		})
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(nuevoAgente)
	})

	mux.HandleFunc("/api/eliminar-agente", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" && r.Method != "DELETE" {
			http.Error(w, "Método no permitido", 405)
			return
		}
		var req struct {
			ID string `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "JSON inválido: "+err.Error(), 400)
			return
		}
		if req.ID == "" {
			http.Error(w, "ID de agente requerido", 400)
			return
		}
		n.mu.Lock()
		defer n.mu.Unlock()
		if _, exists := n.agentes[req.ID]; !exists {
			http.Error(w, "Agente no encontrado", 404)
			return
		}
		delete(n.agentes, req.ID)
		n.Auditoria("AGENTE_ELIMINADO", fmt.Sprintf("ID: %s", req.ID))
		dAg, _ := json.MarshalIndent(n.agentes, "", "  ")
		if err := os.WriteFile("alset_state.json", dAg, 0644); err != nil {
			fmt.Printf("⚠️ Error guardando estado: %v\n", err)
		}
		go n.SincronizarConPares()
		go n.broadcastPulse("agent_deleted", map[string]interface{}{
			"id":   req.ID,
			"time": time.Now().Unix(),
		})
		fmt.Printf("🗑️ Agente eliminado: %s\n", req.ID)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":  "deleted",
			"id":      req.ID,
			"message": "Agente eliminado correctamente",
		})
	})

	mux.HandleFunc("/api/modificar-agente", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" && r.Method != "PUT" {
			http.Error(w, "Método no permitido", 405)
			return
		}
		var req struct {
			ID          string  `json:"id"`
			BalanceUTXO float64 `json:"balance_utxo"`
			RootCID     string  `json:"root_cid"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "JSON inválido", 400)
			return
		}
		if req.ID == "" {
			http.Error(w, "ID de agente requerido", 400)
			return
		}
		n.mu.Lock()
		defer n.mu.Unlock()
		if agent, exists := n.agentes[req.ID]; exists {
			if req.BalanceUTXO != 0 {
				agent.BalanceUTXO = req.BalanceUTXO
			}
			if req.RootCID != "" {
				agent.RootCID = req.RootCID
			}
			agent.UltimaActual = time.Now().Unix()
			n.Auditoria("AGENTE_MODIFICADO", fmt.Sprintf("ID: %s | Balance: %.2f | RootCID: %s", req.ID, req.BalanceUTXO, req.RootCID))
			n.PersistirLocamente()
			go n.broadcastPulse("agent_updated", map[string]interface{}{
				"id":      req.ID,
				"balance": req.BalanceUTXO,
				"root":    req.RootCID,
				"time":    time.Now().Unix(),
			})
			json.NewEncoder(w).Encode(map[string]interface{}{
				"status": "updated",
				"agent":  agent,
			})
		} else {
			http.Error(w, "Agente no encontrado", 404)
		}
	})

	// DNS
	mux.HandleFunc("/api/dns/list", func(w http.ResponseWriter, r *http.Request) {
		n.mu.RLock()
		defer n.mu.RUnlock()
		json.NewEncoder(w).Encode(map[string]interface{}{
			"nombres": n.nombres,
		})
	})

	mux.HandleFunc("/api/dns/resolve", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Método no permitido", 405)
			return
		}
		var req struct {
			Alias string `json:"alias"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "JSON inválido", 400)
			return
		}
		n.mu.RLock()
		agentID, exists := n.nombres[req.Alias]
		n.mu.RUnlock()
		if !exists {
			http.Error(w, "Nombre no encontrado", 404)
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"alias":    req.Alias,
			"agent_id": agentID,
			"status":   "active",
		})
	})

	mux.HandleFunc("/api/dns/delete", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Método no permitido", 405)
			return
		}
		var req struct {
			Alias string `json:"alias"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "JSON inválido", 400)
			return
		}
		n.mu.Lock()
		delete(n.nombres, req.Alias)
		n.mu.Unlock()
		n.PersistirLocamente()
		n.Auditoria("DNS_ELIMINADO", fmt.Sprintf("Alias: %s", req.Alias))
		json.NewEncoder(w).Encode(map[string]string{
			"status": "deleted",
			"alias":  req.Alias,
		})
	})

	// Network
	mux.HandleFunc("/api/network/peers", func(w http.ResponseWriter, r *http.Request) {
		peers := n.host.Network().Peers()
		peerInfo := make([]map[string]interface{}, 0, len(peers))
		for _, p := range peers {
			peerInfo = append(peerInfo, map[string]interface{}{
				"id":        p.String(),
				"addresses": n.host.Network().Peerstore().Addrs(p),
				"connected": n.host.Network().Connectedness(p).String(),
			})
		}
		json.NewEncoder(w).Encode(peerInfo)
	})

	// Lisp AI
	mux.HandleFunc("/api/lispai", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Método no permitido", 405)
			return
		}
		var req struct {
			Cmd string `json:"cmd"`
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "Error leyendo cuerpo", 400)
			return
		}
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, "JSON inválido", 400)
			return
		}
		res, err := n.lisp.Eval(req.Cmd)
		if err != nil {
			json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{"resultado": res})
	})

	// Prism Credentials
	mux.HandleFunc("/api/prism/verificar", func(w http.ResponseWriter, r *http.Request) {
		certCID := r.URL.Query().Get("cid")
		if certCID == "" {
			http.Error(w, "CID requerido", 400)
			return
		}
		certBytes, err := n.BuscarContenidoPorCID(certCID)
		if err != nil {
			n.Auditoria("VERIFICACION_FALLIDA", fmt.Sprintf("CID: %s | Motivo: No encontrado", certCID))
			w.WriteHeader(404)
			json.NewEncoder(w).Encode(map[string]string{"error": "Certificado no encontrado"})
			return
		}
		var vc map[string]interface{}
		if err := json.Unmarshal(certBytes, &vc); err != nil {
			n.Auditoria("VERIFICACION_ERROR", fmt.Sprintf("CID: %s | Motivo: JSON inválido", certCID))
			http.Error(w, "JSON inválido", 400)
			return
		}
		proofInterface, hasProof := vc["proof"]
		if !hasProof {
			n.Auditoria("VERIFICACION_ERROR", fmt.Sprintf("CID: %s | Motivo: Sin proof", certCID))
			http.Error(w, "Certificado sin prueba", 400)
			return
		}
		proof, ok := proofInterface.(map[string]interface{})
		if !ok {
			http.Error(w, "Proof inválido", 400)
			return
		}
		signatureStr := ""
		if pv, ok := proof["proofValue"]; ok {
			signatureStr, _ = pv.(string)
		} else if jws, ok := proof["jws"]; ok {
			signatureStr, _ = jws.(string)
		}
		if signatureStr == "" {
			http.Error(w, "Firma no encontrada", 400)
			return
		}
		firmaBytes, err := hex.DecodeString(signatureStr)
		if err != nil {
			http.Error(w, "Firma inválida", 400)
			return
		}
		vcWithoutProof := make(map[string]interface{})
		for k, v := range vc {
			if k != "proof" {
				vcWithoutProof[k] = v
			}
		}
		canonicalBytes, err := canonicalizeJSON(vcWithoutProof)
		if err != nil {
			http.Error(w, "Error canonicalizando", 500)
			return
		}
		rawKey, _ := n.masterPrivKey.GetPublic().Raw()
		pubNative := ed25519.PublicKey(rawKey)
		esFirmaValida := ed25519.Verify(pubNative, canonicalBytes, firmaBytes)
		estaRevocado := false
		motivoRevocacion := ""
		n.mu.RLock()
		for _, blockData := range n.blockstore {
			var rev map[string]interface{}
			if err := json.Unmarshal(blockData, &rev); err != nil {
				continue
			}
			if revType, ok := rev["type"]; ok {
				var typeStr string
				switch t := revType.(type) {
				case string:
					typeStr = t
				case []interface{}:
					if len(t) > 0 {
						if s, ok := t[0].(string); ok {
							typeStr = s
						}
					}
				}
				if typeStr == "RevocationList2020Credential" {
					if subject, ok := rev["credentialSubject"].(map[string]interface{}); ok {
						if revokedCID, ok := subject["revokedCredential"].(string); ok && revokedCID == certCID {
							estaRevocado = true
							if reason, ok := subject["revocationReason"].(string); ok {
								motivoRevocacion = reason
							}
							break
						}
					}
				}
			}
		}
		n.mu.RUnlock()
		statusVerdad := "AUTÉNTICO"
		auditAccion := "VC_VERIFICADO_OK"
		if !esFirmaValida {
			statusVerdad = "FALSIFICADO / INVÁLIDO"
			auditAccion = "ALERTA_FRAUDE_FIRMA"
		} else if estaRevocado {
			statusVerdad = "REVOCADO"
			auditAccion = "CONSULTA_VC_REVOCADO"
		}
		n.Auditoria(auditAccion, fmt.Sprintf("CID: %s | Status: %s", certCID, statusVerdad))
		credentialSubject := map[string]interface{}{}
		if cs, ok := vc["credentialSubject"]; ok {
			if csMap, ok := cs.(map[string]interface{}); ok {
				credentialSubject = csMap
			}
		}
		response := map[string]interface{}{
			"cid_consultado":  certCID,
			"status_integral": statusVerdad,
			"firma_valida":    esFirmaValida,
			"revocado":        estaRevocado,
			"info_revocacion": map[string]string{"motivo": motivoRevocacion},
			"detalles": map[string]interface{}{
				"issuer":            vc["issuer"],
				"issuanceDate":      vc["issuanceDate"],
				"credentialSubject": credentialSubject,
			},
			"nodo_verificador": n.host.ID().String(),
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	})

	mux.HandleFunc("/api/prism/revocar", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Método no permitido", 405)
			return
		}
		var req struct {
			CID    string `json:"cid"`
			Motivo string `json:"motivo"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "JSON inválido", 400)
			return
		}
		if req.CID == "" {
			http.Error(w, "CID requerido", 400)
			return
		}
		if req.Motivo == "" {
			req.Motivo = "Revocado por administrador"
		}
		_, err := n.BuscarContenidoPorCID(req.CID)
		if err != nil {
			http.Error(w, "Certificado no encontrado", 404)
			return
		}
		fecha := time.Now().Format(time.RFC3339)
		mensaje := fmt.Sprintf("REVOKE|%s|%s", req.CID, fecha)
		firma, err := n.masterPrivKey.Sign([]byte(mensaje))
		if err != nil {
			http.Error(w, "Error firmando", 500)
			return
		}
		revocationTicket := map[string]interface{}{
			"@context":     "https://www.w3.org/2018/credentials/v1",
			"id":           fmt.Sprintf("urn:uuid:%s", req.CID),
			"type":         []string{"RevocationList2020Credential"},
			"issuer":       "did:prism:tec:institutional",
			"issuanceDate": fecha,
			"credentialSubject": map[string]interface{}{
				"id":                fmt.Sprintf("did:prism:%s", req.CID[:16]),
				"revokedCredential": req.CID,
				"revocationReason":  req.Motivo,
				"revocationDate":    fecha,
			},
			"proof": map[string]interface{}{
				"type":               "Ed25519Signature2020",
				"created":            fecha,
				"verificationMethod": "did:prism:tec:institutional#key-1",
				"proofPurpose":       "assertionMethod",
				"jws":                hex.EncodeToString(firma),
			},
		}
		ticketBytes, _ := json.Marshal(revocationTicket)
		revokeCID, err := n.GenerarCID(ticketBytes)
		if err != nil {
			http.Error(w, "Error generando CID", 500)
			return
		}
		n.Auditoria("CERTIFICADO_REVOCADO",
			fmt.Sprintf("Cert: %s | Motivo: %s", req.CID, req.Motivo))
		update := map[string]string{"tipo": "revocacion_update", "cid": revokeCID}
		msg, _ := json.Marshal(update)
		n.topic.Publish(n.ctx, msg)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":               "revocado",
			"ticket_cid":           revokeCID,
			"certificado_revocado": req.CID,
			"fecha":                fecha,
		})
	})

	mux.HandleFunc("/api/prism/sellar", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			CID string `json:"cid"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "JSON inválido", 400)
			return
		}
		res, _ := n.lisp.Eval(fmt.Sprintf(`(sellar-documento "%s")`, req.CID))
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":          "Certificado Generado",
			"entidad":         "Prism@.TEC - Garante de la Verdad Digital",
			"titular":         "Dayanis Pérez Soria",
			"certificado_cid": res,
		})
	})

	// Admin
	mux.HandleFunc("/api/admin/update-pass", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			NuevaClave string `json:"nuevaClave"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "JSON inválido", 400)
			return
		}
		hashedPass, _ := bcrypt.GenerateFromPassword([]byte(req.NuevaClave), bcrypt.DefaultCost)
		config := NodoConfig{
			AdminPassHash: string(hashedPass),
			LastUpdate:    time.Now().Unix(),
			Version:       "4.0.0-PTEC-AN",
		}
		configBytes, _ := json.Marshal(config)
		cidStr, _ := n.GenerarCID(configBytes)
		n.Auditoria("SEGURIDAD_PASSWORD_UPDATE", fmt.Sprintf("Nuevo CID de config: %s", cidStr))
		n.AnunciarNuevoBloque(cidStr)
		fmt.Printf("🔒 [SEGURIDAD] Nueva configuración sellada con CID: %s\n", cidStr)
		json.NewEncoder(w).Encode(map[string]string{"config_cid": cidStr})
	})

	mux.HandleFunc("/api/admin/login", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			CID   string `json:"config_cid"`
			Clave string `json:"clave"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Solicitud inválida", 400)
			return
		}
		configBytes, err := n.BuscarContenidoPorCID(req.CID)
		if err != nil {
			w.WriteHeader(401)
			json.NewEncoder(w).Encode(map[string]string{"error": "Configuración no encontrada"})
			return
		}
		var config NodoConfig
		json.Unmarshal(configBytes, &config)
		err = bcrypt.CompareHashAndPassword([]byte(config.AdminPassHash), []byte(req.Clave))
		if err != nil {
			w.WriteHeader(401)
			json.NewEncoder(w).Encode(map[string]string{"error": "Clave incorrecta"})
			return
		}
		json.NewEncoder(w).Encode(map[string]interface{}{"status": "authorized", "node": n.host.ID().String()})
	})

	// Audit
	mux.HandleFunc("/api/audit/log", func(w http.ResponseWriter, r *http.Request) {
		data, err := os.ReadFile("audit.jsonl")
		if err != nil {
			json.NewEncoder(w).Encode([]interface{}{})
			return
		}
		lines := strings.Split(string(data), "\n")
		logs := make([]map[string]interface{}, 0)
		for _, line := range lines {
			if line == "" {
				continue
			}
			var logEntry map[string]interface{}
			if err := json.Unmarshal([]byte(line), &logEntry); err == nil {
				logs = append(logs, logEntry)
			}
		}
		for i, j := 0, len(logs)-1; i < j; i, j = i+1, j-1 {
			logs[i], logs[j] = logs[j], logs[i]
		}
		json.NewEncoder(w).Encode(logs)
	})

	// IA endpoints (resumidos para no exceder el límite)
	mux.HandleFunc("/api/ia/configurar", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Método no permitido", 405)
			return
		}
		var req struct {
			NeuronType     string  `json:"neuron_type"`
			SpikeThreshold float64 `json:"spike_threshold"`
			LeakRate       float64 `json:"leak_rate"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "JSON inválido", 400)
			return
		}
		done := make(chan bool, 1)
		go func() {
			n.mu.Lock()
			defer n.mu.Unlock()
			if n.neuralState == nil {
				n.neuralState = &NeuralState{
					MembranePotential: 0,
					SpikeThreshold:    0.6,
					LeakRate:          0.01,
					NeuronType:        "hidden",
					Synapses:          make(map[string]SynapticWeight),
				}
			}
			if req.NeuronType != "" {
				n.neuralState.NeuronType = req.NeuronType
			}
			if req.SpikeThreshold > 0 && req.SpikeThreshold <= 1 {
				n.neuralState.SpikeThreshold = req.SpikeThreshold
			}
			if req.LeakRate > 0 && req.LeakRate <= 1 {
				n.neuralState.LeakRate = req.LeakRate
			}
			done <- true
		}()
		select {
		case <-done:
			go n.persistirEstadoNeuronal()
			json.NewEncoder(w).Encode(map[string]interface{}{
				"status": "configured",
				"config": n.neuralState,
			})
		case <-time.After(5 * time.Second):
			http.Error(w, "Timeout", 500)
		}
	})

	mux.HandleFunc("/api/ia/inferir", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Método no permitido", 405)
			return
		}
		var req struct {
			Entrada []float64 `json:"entrada"`
			Timeout int       `json:"timeout"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "JSON inválido", 400)
			return
		}
		if len(req.Entrada) == 0 {
			req.Entrada = []float64{0}
		}
		var output float64 = 0
		for _, val := range req.Entrada {
			output += val
		}
		if len(req.Entrada) > 0 {
			output = output / float64(len(req.Entrada))
		}
		output = 1.0 / (1.0 + math.Exp(-output))
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":       "success",
			"output":       []float64{output},
			"processed_by": n.host.ID().String(),
			"process_time": time.Now().UnixNano(),
		})
		go func() {
			if n.topic != nil {
				requestID := generarUUID()
				inferenceReq := InferenceRequest{
					RequestID:    requestID,
					InputData:    req.Entrada,
					OriginNodeID: n.host.ID().String(),
					TTL:          3,
				}
				data, _ := json.Marshal(inferenceReq)
				update := map[string]string{
					"tipo": "inference_request",
					"data": string(data),
				}
				msgData, _ := json.Marshal(update)
				n.topic.Publish(n.ctx, msgData)
			}
		}()
	})

	mux.HandleFunc("/api/ia/aprender", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Método no permitido", 405)
			return
		}
		var req struct {
			Entrada         []float64 `json:"entrada"`
			SalidaEsperada  []float64 `json:"salida_esperada"`
			TasaAprendizaje float64   `json:"tasa_aprendizaje"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "JSON inválido", 400)
			return
		}
		tasa := req.TasaAprendizaje
		if tasa <= 0 {
			tasa = 0.01
		}
		n.mu.Lock()
		if n.neuralState != nil {
			for target, syn := range n.neuralState.Synapses {
				newWeight := syn.Weight + tasa*(1-syn.Weight)
				if newWeight > 1 {
					newWeight = 1
				}
				syn.Weight = newWeight
				syn.SuccessfulFires++
				n.neuralState.Synapses[target] = syn
			}
		}
		n.mu.Unlock()
		go n.persistirEstadoNeuronal()
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status": "learning_completed",
			"tasa":   tasa,
		})
	})

	mux.HandleFunc("/api/ia/memoria/buscar", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Método no permitido", 405)
			return
		}
		var req struct {
			Consulta string `json:"consulta"`
			Limit    int    `json:"limit"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "JSON inválido", 400)
			return
		}
		if req.Limit <= 0 {
			req.Limit = 10
		}
		resultados := []map[string]interface{}{}
		n.mu.RLock()
		for cid, data := range n.blockstore {
			if strings.Contains(string(data), req.Consulta) {
				resultados = append(resultados, map[string]interface{}{
					"cid":  cid,
					"data": string(data),
				})
				if len(resultados) >= req.Limit {
					break
				}
			}
		}
		n.mu.RUnlock()
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":  "ok",
			"query":   req.Consulta,
			"results": resultados,
			"count":   len(resultados),
		})
	})

	mux.HandleFunc("/api/ia/topologia", func(w http.ResponseWriter, r *http.Request) {
		peers := n.host.Network().Peers()
		vecinosInfo := []map[string]interface{}{}
		n.mu.RLock()
		neuronType := "hidden"
		synapsesCount := 0
		if n.neuralState != nil {
			neuronType = n.neuralState.NeuronType
			synapsesCount = len(n.neuralState.Synapses)
		}
		for _, p := range peers {
			weight := 0.0
			fires := int64(0)
			tieneSinapsis := false
			if n.neuralState != nil {
				if s, ok := n.neuralState.Synapses[p.String()]; ok {
					weight = s.Weight
					fires = s.SuccessfulFires
					tieneSinapsis = true
				}
			}
			vecinosInfo = append(vecinosInfo, map[string]interface{}{
				"peer_id":   p.String(),
				"connected": n.host.Network().Connectedness(p).String(),
				"synaptic_weight": map[string]interface{}{
					"exists": tieneSinapsis,
					"weight": weight,
					"fires":  fires,
				},
			})
		}
		n.mu.RUnlock()
		json.NewEncoder(w).Encode(map[string]interface{}{
			"neuron_id":   n.host.ID().String(),
			"neuron_type": neuronType,
			"peers_count": len(peers),
			"synapses":    synapsesCount,
			"peers":       vecinosInfo,
		})
	})

	mux.HandleFunc("/api/ia/estado", func(w http.ResponseWriter, r *http.Request) {
		n.mu.RLock()
		defer n.mu.RUnlock()
		if n.neuralState == nil {
			json.NewEncoder(w).Encode(map[string]interface{}{
				"status": "not_initialized",
			})
			return
		}
		sinapsisList := []map[string]interface{}{}
		for target, s := range n.neuralState.Synapses {
			sinapsisList = append(sinapsisList, map[string]interface{}{
				"target":           target,
				"weight":           s.Weight,
				"successful_fires": s.SuccessfulFires,
				"last_updated":     s.LastUpdated,
			})
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":             "active",
			"neuron_type":        n.neuralState.NeuronType,
			"membrane_potential": n.neuralState.MembranePotential,
			"spike_threshold":    n.neuralState.SpikeThreshold,
			"leak_rate":          n.neuralState.LeakRate,
			"last_spike_time":    n.neuralState.LastSpikeTime,
			"synapses_count":     len(n.neuralState.Synapses),
			"synapses":           sinapsisList,
		})
	})

	mux.HandleFunc("/api/ia/metricas", func(w http.ResponseWriter, r *http.Request) {
		n.mu.RLock()
		defer n.mu.RUnlock()
		totalSpikes := int64(0)
		pesoPromedio := 0.0
		synapseCount := 0
		if n.neuralState != nil {
			synapseCount = len(n.neuralState.Synapses)
			for _, s := range n.neuralState.Synapses {
				totalSpikes += s.SuccessfulFires
				pesoPromedio += s.Weight
			}
			if synapseCount > 0 {
				pesoPromedio /= float64(synapseCount)
			}
		}
		membrane := 0.0
		if n.neuralState != nil {
			membrane = n.neuralState.MembranePotential
		}
		json.NewEncoder(w).Encode(map[string]interface{}{
			"total_synaptic_connections": synapseCount,
			"average_synaptic_weight":    pesoPromedio,
			"total_successful_spikes":    totalSpikes,
			"current_membrane_potential": membrane,
			"uptime":                     time.Now().Unix() - n.startTime,
		})
	})

	mux.HandleFunc("/api/ia/sinapsis/conectar", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Método no permitido", 405)
			return
		}
		var req struct {
			NodoDestino string  `json:"nodo_destino"`
			PesoInicial float64 `json:"peso_inicial"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "JSON inválido", 400)
			return
		}
		if req.NodoDestino == "" {
			http.Error(w, "nodo_destino requerido", 400)
			return
		}
		if req.PesoInicial <= 0 {
			req.PesoInicial = 0.5
		}
		if req.PesoInicial > 1 {
			req.PesoInicial = 1
		}
		done := make(chan bool, 1)
		go func() {
			n.mu.Lock()
			defer n.mu.Unlock()
			if n.neuralState == nil {
				n.neuralState = &NeuralState{
					MembranePotential: 0,
					SpikeThreshold:    0.6,
					LeakRate:          0.01,
					NeuronType:        "hidden",
					Synapses:          make(map[string]SynapticWeight),
				}
			}
			n.neuralState.Synapses[req.NodoDestino] = SynapticWeight{
				TargetNeuronID: req.NodoDestino,
				Weight:         req.PesoInicial,
				LastUpdated:    time.Now().Unix(),
			}
			done <- true
		}()
		select {
		case <-done:
			go n.persistirEstadoNeuronal()
			go func() {
				update := map[string]string{
					"tipo":          "synaptic_update",
					"neuronas_pre":  n.host.ID().String(),
					"neuronas_post": req.NodoDestino,
					"exito":         "true",
					"peso":          fmt.Sprintf("%f", req.PesoInicial),
				}
				if data, err := json.Marshal(update); err == nil && n.topic != nil {
					n.topic.Publish(n.ctx, data)
				}
			}()
			json.NewEncoder(w).Encode(map[string]interface{}{
				"status": "connected",
				"target": req.NodoDestino,
				"weight": req.PesoInicial,
			})
		case <-time.After(5 * time.Second):
			http.Error(w, "Timeout", 500)
		}
	})

	mux.HandleFunc("/api/ia/sinapsis/clear", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" && r.Method != "DELETE" {
			http.Error(w, "Método no permitido", 405)
			return
		}
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.neuralState != nil {
			oldCount := len(n.neuralState.Synapses)
			n.neuralState.Synapses = make(map[string]SynapticWeight)
			n.persistirEstadoNeuronal()
			n.Auditoria("SINAPSIS_LIMPIADAS", fmt.Sprintf("Sinapsis eliminadas: %d", oldCount))
			json.NewEncoder(w).Encode(map[string]interface{}{
				"status":           "cleared",
				"synapses_removed": oldCount,
			})
		} else {
			json.NewEncoder(w).Encode(map[string]interface{}{
				"status":           "already_empty",
				"synapses_removed": 0,
			})
		}
	})

	// Apps
	mux.HandleFunc("/api/apps/register", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
			err := r.ParseMultipartForm(50 << 20)
			if err != nil {
				http.Error(w, "Error parsing form: "+err.Error(), 400)
				return
			}
			appName := r.FormValue("appName")
			if appName == "" {
				http.Error(w, "appName required", 400)
				return
			}
			appDir := filepath.Join(staticDir, "apps", appName)
			if err := os.MkdirAll(appDir, 0755); err != nil {
				http.Error(w, "Error creating app directory: "+err.Error(), 500)
				return
			}
			files := r.MultipartForm.File["files"]
			var savedFiles []string
			for _, fileHeader := range files {
				file, err := fileHeader.Open()
				if err != nil {
					continue
				}
				defer file.Close()
				filename := fileHeader.Filename
				targetPath := filepath.Join(appDir, filename)
				if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
					continue
				}
				data, err := io.ReadAll(file)
				if err != nil {
					continue
				}
				if err := os.WriteFile(targetPath, data, 0644); err != nil {
					continue
				}
				savedFiles = append(savedFiles, filename)
			}
			if len(savedFiles) == 0 {
				http.Error(w, "No files were saved", 400)
				return
			}
			fmt.Printf("📁 Archivos guardados en: %s (%d archivos)\n", appDir, len(savedFiles))
			cid, err := n.IpfsAddDirectory(appDir)
			if err != nil {
				fmt.Printf("⚠️ Error uploading to IPFS: %v\n", err)
			}
			appID := fmt.Sprintf("app-%s-%d", appName, time.Now().Unix())
			createCmd := fmt.Sprintf(`(crear-agente "%s")`, appID)
			n.lisp.Eval(createCmd)
			if cid != "" {
				setRootCmd := fmt.Sprintf(`(set-agent-root "%s" "%s")`, appID, cid)
				n.lisp.Eval(setRootCmd)
			}
			registerCmd := fmt.Sprintf(`(register-name "%s.app.ans" "%s")`, appName, appID)
			n.lisp.Eval(registerCmd)
			indexPath := filepath.Join(appDir, "index.html")
			if _, err := os.Stat(indexPath); os.IsNotExist(err) {
				indexContent := fmt.Sprintf(`<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
    <title>%s</title>
    <style>
        * { margin: 0; padding: 0; box-sizing: border-box; }
        html, body { width: 100%%; height: 100%%; overflow: hidden; background: #000; }
        #app { width: 100vw; height: 100vh; display: flex; }
    </style>
</head>
<body>
    <div id="app"></div>
    <script type="module" src="/apps/%s/%s.js"></script>
</body>
</html>`, appName, appName, appName)
				os.WriteFile(indexPath, []byte(indexContent), 0644)
				fmt.Printf("📄 Index.html creado: %s\n", indexPath)
			}
			json.NewEncoder(w).Encode(map[string]interface{}{
				"status":   "registered",
				"name":     appName,
				"cid":      cid,
				"url":      fmt.Sprintf("/w/%s.app.ans", appName),
				"agent_id": appID,
				"path":     appDir,
				"files":    len(savedFiles),
			})
			return
		}
		var req struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request: "+err.Error(), 400)
			return
		}
		if req.Name == "" {
			http.Error(w, "App name required", 400)
			return
		}
		appPath := filepath.Join(staticDir, "apps", req.Name)
		if _, err := os.Stat(appPath); os.IsNotExist(err) {
			http.Error(w, "App folder not found: "+req.Name, 404)
			return
		}
		cid, err := n.IpfsAddDirectory(appPath)
		if err != nil {
			http.Error(w, "Error uploading to IPFS: "+err.Error(), 500)
			return
		}
		appID := fmt.Sprintf("app-%s-%d", req.Name, time.Now().Unix())
		createCmd := fmt.Sprintf(`(crear-agente "%s")`, appID)
		n.lisp.Eval(createCmd)
		setRootCmd := fmt.Sprintf(`(set-agent-root "%s" "%s")`, appID, cid)
		n.lisp.Eval(setRootCmd)
		registerCmd := fmt.Sprintf(`(register-name "%s.app.ans" "%s")`, req.Name, appID)
		n.lisp.Eval(registerCmd)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"status":   "registered",
			"name":     req.Name,
			"cid":      cid,
			"url":      fmt.Sprintf("/w/%s.app.ans", req.Name),
			"agent_id": appID,
		})
	})

	mux.HandleFunc("/api/apps/list", func(w http.ResponseWriter, r *http.Request) {
		appsDir := filepath.Join(staticDir, "apps")
		entries, err := os.ReadDir(appsDir)
		if err != nil {
			json.NewEncoder(w).Encode([]interface{}{})
			return
		}
		var apps []map[string]interface{}
		for _, entry := range entries {
			if entry.IsDir() {
				apps = append(apps, map[string]interface{}{
					"name": entry.Name(),
					"path": fmt.Sprintf("/static/apps/%s", entry.Name()),
				})
			}
		}
		json.NewEncoder(w).Encode(apps)
	})

	// Módulos
	mux.HandleFunc("/api/modulos", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "GET":
			n.listarModulos(w, r)
		case "POST":
			n.crearModulo(w, r)
		default:
			http.Error(w, "Método no permitido", 405)
		}
	})
	mux.HandleFunc("/api/modulos/", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "GET":
			n.obtenerModulo(w, r)
		case "PUT":
			n.actualizarModulo(w, r)
		case "DELETE":
			n.eliminarModulo(w, r)
		default:
			http.Error(w, "Método no permitido", 405)
		}
	})

	// Entidades
	mux.HandleFunc("/api/entidades", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "GET":
			n.listarEntidades(w, r)
		case "POST":
			n.crearEntidad(w, r)
		default:
			http.Error(w, "Método no permitido", 405)
		}
	})
	mux.HandleFunc("/api/entidades/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/relaciones") {
			n.obtenerRelacionesDeEntidad(w, r)
			return
		}
		switch r.Method {
		case "GET":
			n.obtenerEntidad(w, r)
		default:
			http.Error(w, "Método no permitido", 405)
		}
	})

	// Relaciones
	mux.HandleFunc("/api/relaciones", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "GET":
			n.listarRelaciones(w, r)
		case "POST":
			n.crearRelacion(w, r)
		default:
			http.Error(w, "Método no permitido", 405)
		}
	})

	// Auth
	mux.HandleFunc("/api/auth/token", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "POST":
			n.crearTokenEndpoint(w, r)
		default:
			http.Error(w, "Método no permitido", 405)
		}
	})
	mux.HandleFunc("/api/auth/validate", n.validarTokenEndpoint)
	mux.HandleFunc("/api/auth/revoke", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "POST":
			n.revocarTokenEndpoint(w, r)
		default:
			http.Error(w, "Método no permitido", 405)
		}
	})

	// Roles
	mux.HandleFunc("/api/roles", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "POST":
			n.asignarRol(w, r)
		default:
			http.Error(w, "Método no permitido", 405)
		}
	})
	mux.HandleFunc("/api/roles/", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case "GET":
			n.obtenerRoles(w, r)
		default:
			http.Error(w, "Método no permitido", 405)
		}
	})

	// PoH
	mux.HandleFunc("/api/poh/event", n.handlePoHEvent)
	mux.HandleFunc("/api/poh/proof", n.handlePoHProof)

	fmt.Printf("🚀 Prisma Tec API activa en puerto %s (con pulsos SSE)\n", port)
	log.Fatal(http.ListenAndServe(":"+port, mux))
}

// === INICIALIZACIÓN DEL NODO ===

func (n *NodoAlset) Init() {
	n.LoadMasterKey()
	n.startTime = time.Now().Unix()
	priv, _, _ := crypto.GenerateKeyPairWithReader(crypto.Ed25519, 2048, rand.Reader)
	h, _ := libp2p.New(libp2p.Identity(priv), libp2p.ListenAddrStrings("/ip4/0.0.0.0/tcp/0"))
	n.host = h
	n.blockstore = make(map[string][]byte)
	n.agentes = make(map[string]*Agente)
	n.nombres = make(map[string]string)
	n.pendingInferences = make(map[string]chan InferenceResponse)
	n.pendingMemoryQueries = make(map[string]chan MemoryResponse)
	n.hebbianMemory = make(map[string]float64)
	n.pulseSubscribers = make(map[*SSESubscriber]bool)
	n.pulseClients = make(map[string]*PulseClient)

	n.CargarEstado()
	n.neuralState = &NeuralState{
		MembranePotential: 0,
		LastSpikeTime:     0,
		SpikeThreshold:    0.6,
		LeakRate:          0.01,
		RefractoryPeriod:  1000000,
		Synapses:          make(map[string]SynapticWeight),
		NeuronType:        "input",
	}
	n.cargarPesosSinapsis()
	n.datastore = ds_sync.MutexWrap(datastore.NewMapDatastore())
	ps, _ := pubsub.NewGossipSub(n.ctx, n.host)
	n.pubsub = ps
	n.topic, _ = n.pubsub.Join(AlsetGossipTopic)
	n.host.SetStreamHandler(AlsetDataExchangeID, n.handleDataExchange)
	n.kademlia, _ = dht.New(n.ctx, n.host, dht.Mode(dht.ModeServer))
	go n.kademlia.Bootstrap(n.ctx)
	n.lisp = NewLispEvaluator(n)
	mdns.NewMdnsService(n.host, "alset-mesh", &discoveryNotifee{h: n.host}).Start()
	go n.EscucharGossip()
	go n.startPulseClients()
}

type discoveryNotifee struct{ h host.Host }

func (d *discoveryNotifee) HandlePeerFound(pi peer.AddrInfo) {
	d.h.Connect(context.Background(), pi)
}

// === MAIN ===

func main() {
	fmt.Println("🌐 PRISM@.TEC ALSET NET (P.TEC-AN) v4.0 - Con Pulsos SSE")
	fmt.Println("📦 Sistema Híbrido Go + Lisp con IA Distribuida, VC, UTXO, PoH y ZKP")
	fmt.Println("🧠 Con IA Distribuida: Neuronas, Sinapsis, Inferencia Distribuida y Memoria Distribuida")
	fmt.Println("⚡ Con sistema de pulsos SSE para comunicación resiliente")

	port := "8080"
	if len(os.Args) > 1 {
		port = os.Args[1]
	}

	nodo := &NodoAlset{
		ctx:                  context.Background(),
		agentes:              make(map[string]*Agente),
		pendingInferences:    make(map[string]chan InferenceResponse),
		pendingMemoryQueries: make(map[string]chan MemoryResponse),
		hebbianMemory:        make(map[string]float64),
	}

	// Configurar GitHub Persistence
	githubToken := os.Getenv("GITHUB_TOKEN")
	githubOwner := os.Getenv("GITHUB_OWNER")
	githubRepo := os.Getenv("GITHUB_REPO")

	if githubToken != "" && githubOwner != "" && githubRepo != "" {
		nodo.github = NewGitHubPersistence(githubOwner, githubRepo, "alset_data", githubToken)
		fmt.Println("✅ GitHub persistence configurado correctamente")
		fmt.Printf("   Repo: %s/%s\n", githubOwner, githubRepo)
	} else {
		fmt.Println("ℹ️ GitHub persistence NO configurado (opcional)")
		if os.Getenv("RENDER") == "" {
			fmt.Println("   Para configurar: GITHUB_TOKEN, GITHUB_OWNER, GITHUB_REPO")
		}
	}

	mathrand.Seed(time.Now().UnixNano())
	nodo.Init()
	nodo.Auditoria("SISTEMA_START", fmt.Sprintf("Nodo Online en puerto %s", port))
	go nodo.startHTTPServer(port)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	nodo.Auditoria("SISTEMA_STOP", "Apagado del nodo")
	nodo.PersistirLocamente()
	fmt.Println("👋 Nodo apagado correctamente")
}
