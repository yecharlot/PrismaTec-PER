package per

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"time"
)

const ReplicationHistoryHTTPPath = "/v1/history"
const historyProtocolVersion = 1

type replicationHistoryPayload struct {
	Version int `json:"version"`
	SignerNodeID NodeID `json:"signer_node_id"`
	RootCID RootCID `json:"root_cid"`
	Records []Record `json:"records"`
}
type signedReplicationHistory struct {
	replicationHistoryPayload
	Signature []byte `json:"signature"`
}

// AtomicHistoryAppender validates the complete remote snapshot against the current
// local prefix and appends its missing suffix as one serialized journal operation.
type AtomicHistoryAppender interface {
	AppendVerifiedHistory(context.Context, RootCID, []Record) (int, error)
}

// HTTPHistorySynchronizer fetches one signed, complete history snapshot and appends
// only the missing suffix. Run it before RecoverEntity; do not sync a journal while
// an Entity for the same RootCID is active in the process.
type HTTPHistorySynchronizerConfig struct {
	Endpoint string
	SourceNodeID NodeID
	SourcePublicKey ed25519.PublicKey
	Store ReplicationJournal
	CustodyProtocol CustodyProtocol
	Client *http.Client
	AllowInsecureHTTP bool
 ContentStore ContentBlockStore
}
type HTTPHistorySynchronizer struct {
	endpoint string
	source NodeID
	publicKey ed25519.PublicKey
	store ReplicationJournal
	custody CustodyProtocol
	client *http.Client
 contentStore ContentBlockStore
}

func NewHTTPHistorySynchronizer(config HTTPHistorySynchronizerConfig) (*HTTPHistorySynchronizer, error) {
	parsed, err := url.Parse(config.Endpoint)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" ||
		parsed.RawQuery != "" || parsed.Path != ReplicationHistoryHTTPPath ||
		config.SourceNodeID == "" || len(config.SourcePublicKey) != ed25519.PublicKeySize || config.Store == nil {
		return nil, ErrInvalidConfig
	}
	if parsed.Scheme != "https" && !(config.AllowInsecureHTTP && parsed.Scheme == "http") {
		return nil, fmt.Errorf("%w: history endpoint must use HTTPS", ErrInvalidConfig)
	}
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if config.Client != nil {
		copied := *config.Client
		copied.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &copied
	}
	return &HTTPHistorySynchronizer{
		endpoint: config.Endpoint, source: config.SourceNodeID,
		publicKey: append(ed25519.PublicKey(nil), config.SourcePublicKey...),
		store: config.Store, custody: config.CustodyProtocol, client: client, contentStore:config.ContentStore,
	}, nil
}

// Sync verifies the source signature, the complete causal history, and the local
// common prefix before persisting the missing suffix. It is idempotent and resumable.
func (s *HTTPHistorySynchronizer) Sync(ctx context.Context, root RootCID) (int, error) {
	if root == "" { return 0, ErrInvalidProposal }
	requestURL := s.endpoint + "?root_cid=" + url.QueryEscape(string(root))
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil { return 0, err }
	response, err := s.client.Do(request)
	if err != nil { return 0, fmt.Errorf("per: fetch remote history: %w", err) }
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return 0, fmt.Errorf("per: history source returned HTTP %d", response.StatusCode)
	}
	mediaType, _, mediaErr := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if mediaErr != nil || mediaType != "application/json" { return 0, fmt.Errorf("%w: invalid history response media type", ErrInvalidJournal) }
	body, err := io.ReadAll(io.LimitReader(response.Body, maxReplicationBody+1))
	if err != nil { return 0, err }
	if len(body) > maxReplicationBody { return 0, fmt.Errorf("%w: history response exceeds size limit", ErrInvalidJournal) }
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var envelope signedReplicationHistory
	if err := decoder.Decode(&envelope); err != nil { return 0, fmt.Errorf("%w: decode remote history: %v", ErrInvalidJournal, err) }
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF { return 0, fmt.Errorf("%w: trailing history response data", ErrInvalidJournal) }
	payload := envelope.replicationHistoryPayload
	if payload.Version != historyProtocolVersion || payload.SignerNodeID != s.source || payload.RootCID != root || len(payload.Records) == 0 {
		return 0, ErrInvalidJournal
	}
	if payload.Records[len(payload.Records)-1].Identity.NodeID != payload.SignerNodeID {
		return 0, ErrUnauthorized
	}
	canonical, err := json.Marshal(payload)
	if err != nil { return 0, err }
	if len(envelope.Signature) != ed25519.SignatureSize || !ed25519.Verify(s.publicKey, canonical, envelope.Signature) {
		return 0, ErrInvalidHistorySignature
	}
	for _, record := range payload.Records {
		if record.Identity.RootCID != root || record.Evidence.RootCID != root { return 0, ErrIdentityMismatch }
	}
	if err := validateReplicationHistory(ctx, payload.Records, s.custody); err != nil {
		return 0, fmt.Errorf("%w: remote history validation: %v", ErrInvalidJournal, err)
	}
	if err := s.syncHistoryContent(ctx, root, payload.Records); err != nil {
		return 0, fmt.Errorf("per: synchronize versioned content before history append: %w", err)
	}
	local, err := s.store.Load(ctx, root)
	if err != nil { return 0, fmt.Errorf("per: load local history before sync: %w", err) }
	if len(local) > len(payload.Records) { return 0, ErrHistoryDivergence }
	if len(local) > 0 {
		if err := validateReplicationHistory(ctx, local, s.custody); err != nil { return 0, fmt.Errorf("%w: local history validation: %v", ErrInvalidJournal, err) }
		for i := range local {
			if !recordsEqual(local[i], payload.Records[i]) { return 0, ErrHistoryDivergence }
		}
	}
	if appender, ok := s.store.(AtomicHistoryAppender); ok {
		appended, err := appender.AppendVerifiedHistory(ctx, root, payload.Records)
		if err != nil { return appended, fmt.Errorf("per: atomically append synchronized history: %w", err) }
		return appended, nil
	}
	// Generic adapters retain the documented single-writer requirement. FileStore
	// implements AtomicHistoryAppender and closes the prefix-check/append race.
	appended := 0
	for _, record := range payload.Records[len(local):] {
		if err := s.store.Persist(ctx, record); err != nil {
			return appended, fmt.Errorf("per: persist synchronized transition %s: %w", record.Evidence.TransitionID, err)
		}
		appended++
	}
	return appended, nil
}

// serveHistory returns a signed complete journal snapshot. The source must configure
// its current NodeID and private key on HTTPRecordReceiver.
func (receiver *HTTPRecordReceiver) serveHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if receiver.nodeID == "" || len(receiver.privateKey) != ed25519.PrivateKeySize {
		http.Error(w, "signed history export is not configured", http.StatusNotImplemented)
		return
	}
	values := r.URL.Query()
	if len(values) != 1 || len(values["root_cid"]) != 1 || values.Get("root_cid") == "" {
		http.Error(w, "exactly one root_cid query parameter is required", http.StatusBadRequest)
		return
	}
	root := RootCID(values.Get("root_cid"))
	receiver.mu.Lock()
	defer receiver.mu.Unlock()
	records, err := receiver.store.Load(r.Context(), root)
	if err != nil { http.Error(w, "source journal unavailable", http.StatusInternalServerError); return }
	if len(records) == 0 { http.NotFound(w, r); return }
	if records[len(records)-1].Identity.NodeID != receiver.nodeID {
		http.Error(w, "history signer is not the current custodian", http.StatusUnauthorized)
		return
	}
	if err := validateReplicationHistory(r.Context(), records, receiver.custody); err != nil {
		http.Error(w, "source history is invalid", http.StatusInternalServerError)
		return
	}
	payload := replicationHistoryPayload{
		Version: historyProtocolVersion, SignerNodeID: receiver.nodeID, RootCID: root, Records: records,
	}
	canonical, err := json.Marshal(payload)
	if err != nil { http.Error(w, "cannot encode history", http.StatusInternalServerError); return }
	envelope := signedReplicationHistory{
		replicationHistoryPayload: payload,
		Signature: ed25519.Sign(receiver.privateKey, canonical),
	}
	var body bytes.Buffer
	if err := json.NewEncoder(&body).Encode(envelope); err != nil { http.Error(w, "cannot encode history", http.StatusInternalServerError); return }
	if body.Len() > maxReplicationBody { http.Error(w, "history exceeds response size limit", http.StatusRequestEntityTooLarge); return }
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body.Bytes())
}
