package per

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	datastore "github.com/ipfs/go-datastore"
	dsq "github.com/ipfs/go-datastore/query"
)

type CloudflareDatastore struct {
	endpoint, token string
	client          *http.Client
}
type cloudflareKVEntry struct {
	Key   string `json:"key"`
	Value []byte `json:"value"`
}
type cloudflareKVOperation struct {
	Type  string `json:"type"`
	Key   string `json:"key"`
	Value []byte `json:"value,omitempty"`
}
type cloudflareKVCondition struct {
	Key    string `json:"key"`
	Exists bool   `json:"exists"`
	Value  []byte `json:"value,omitempty"`
}
type cloudflareKVRequest struct {
	Operations []cloudflareKVOperation `json:"operations"`
	Checks     []cloudflareKVCondition `json:"checks,omitempty"`
}
type cloudflareKVResponse struct {
	Value      []byte              `json:"value,omitempty"`
	Entries    []cloudflareKVEntry `json:"entries,omitempty"`
	NextCursor string              `json:"nextCursor,omitempty"`
}

func NewCloudflareDatastore(endpoint, token, namespace string) (*CloudflareDatastore, error) {
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	namespace = strings.TrimSpace(namespace)
	parsed, err := url.Parse(endpoint)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || namespace == "" || strings.Contains(namespace, "/") || strings.TrimSpace(token) == "" {
		return nil, ErrInvalidConfig
	}
	return &CloudflareDatastore{endpoint: endpoint + "/v1/" + url.PathEscape(namespace), token: token, client: &http.Client{Timeout: 45 * time.Second}}, nil
}
func (d *CloudflareDatastore) request(ctx context.Context, method, path string, payload any) (*http.Response, error) {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, d.endpoint+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+d.token)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response, err := d.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("per: Cloudflare Durable Object request: %w", err)
	}
	return response, nil
}
func (d *CloudflareDatastore) decode(r *http.Response, target any) error {
	defer r.Body.Close()
	switch r.StatusCode {
	case http.StatusNotFound:
		return datastore.ErrNotFound
	case http.StatusForbidden:
		return ErrPrivateBlockRequired
	case http.StatusConflict:
		return ErrStaleVersion
	}
	if r.StatusCode < 200 || r.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
		return fmt.Errorf("per: Cloudflare Durable Object returned %s: %s", r.Status, strings.TrimSpace(string(data)))
	}
	if target == nil {
		_, err := io.Copy(io.Discard, r.Body)
		return err
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<20)).Decode(target); err != nil {
		return fmt.Errorf("per: decode Cloudflare Durable Object response: %w", err)
	}
	return nil
}
func (d *CloudflareDatastore) Get(ctx context.Context, k datastore.Key) ([]byte, error) {
	r, e := d.request(ctx, http.MethodGet, "/get?key="+url.QueryEscape(k.String()), nil)
	if e != nil {
		return nil, e
	}
	var out cloudflareKVResponse
	if e = d.decode(r, &out); e != nil {
		return nil, e
	}
	return out.Value, nil
}

// GetPublicBlock enforces the Durable Object's atomic privacy check for remote-backed stores.
func (d *CloudflareDatastore) GetPublicBlock(ctx context.Context, cid string) ([]byte, error) {
	return d.getPublicBlock(ctx, cid)
}

func (d *CloudflareDatastore) getPublicBlock(ctx context.Context, cid string) ([]byte, error) {
	r, e := d.request(ctx, http.MethodGet, "/get-public?cid="+url.QueryEscape(cid), nil)
	if e != nil {
		return nil, e
	}
	var out cloudflareKVResponse
	if e = d.decode(r, &out); e != nil {
		return nil, e
	}
	actual, e := ContentCID(out.Value)
	if e != nil || actual != cid {
		return nil, fmt.Errorf("%w: Cloudflare block CID mismatch", ErrCorruptRecord)
	}
	return out.Value, nil
}
func (d *CloudflareDatastore) Has(ctx context.Context, k datastore.Key) (bool, error) {
	_, e := d.Get(ctx, k)
	if errors.Is(e, datastore.ErrNotFound) {
		return false, nil
	}
	return e == nil, e
}
func (d *CloudflareDatastore) GetSize(ctx context.Context, k datastore.Key) (int, error) {
	v, e := d.Get(ctx, k)
	if e != nil {
		return -1, e
	}
	return len(v), nil
}
func (d *CloudflareDatastore) Put(ctx context.Context, k datastore.Key, v []byte) error {
	b, e := d.Batch(ctx)
	if e != nil {
		return e
	}
	if e = b.Put(ctx, k, v); e != nil {
		return e
	}
	return b.Commit(ctx)
}
func (d *CloudflareDatastore) Delete(ctx context.Context, k datastore.Key) error {
	b, e := d.Batch(ctx)
	if e != nil {
		return e
	}
	if e = b.Delete(ctx, k); e != nil {
		return e
	}
	return b.Commit(ctx)
}
func (d *CloudflareDatastore) Sync(ctx context.Context, _ datastore.Key) error { return ctx.Err() }
func (d *CloudflareDatastore) Close() error                                    { return nil }
func (d *CloudflareDatastore) Batch(ctx context.Context) (datastore.Batch, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	return &cloudflareDatastoreBatch{store: d}, nil
}

type cloudflareDatastoreBatch struct {
	store     *CloudflareDatastore
	mu        sync.Mutex
	ops       []cloudflareKVOperation
	committed bool
}

func (b *cloudflareDatastoreBatch) Put(ctx context.Context, k datastore.Key, v []byte) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.committed {
		return fmt.Errorf("per: Cloudflare batch already committed")
	}
	b.ops = append(b.ops, cloudflareKVOperation{Type: "put", Key: k.String(), Value: append([]byte(nil), v...)})
	return nil
}
func (b *cloudflareDatastoreBatch) Delete(ctx context.Context, k datastore.Key) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.committed {
		return fmt.Errorf("per: Cloudflare batch already committed")
	}
	b.ops = append(b.ops, cloudflareKVOperation{Type: "delete", Key: k.String()})
	return nil
}
func (b *cloudflareDatastoreBatch) Commit(ctx context.Context) error { return b.commit(ctx, nil) }
func (b *cloudflareDatastoreBatch) CommitIf(ctx context.Context, checks []cloudflareKVCondition) error {
	return b.commit(ctx, checks)
}
func (b *cloudflareDatastoreBatch) commit(ctx context.Context, checks []cloudflareKVCondition) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.committed {
		return fmt.Errorf("per: Cloudflare batch already committed")
	}
	b.committed = true
	if len(b.ops) == 0 && len(checks) == 0 {
		return nil
	}
	r, e := b.store.request(ctx, http.MethodPost, "/batch", cloudflareKVRequest{Operations: b.ops, Checks: checks})
	if e != nil {
		return e
	}
	return b.store.decode(r, nil)
}
func (d *CloudflareDatastore) Query(ctx context.Context, q dsq.Query) (dsq.Results, error) {
	const pageSize = 4
	entries := make([]dsq.Entry, 0)
	cursor := ""
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		params := url.Values{}
		params.Set("prefix", q.Prefix)
		params.Set("limit", strconv.Itoa(pageSize))
		if cursor != "" {
			params.Set("cursor", cursor)
		}
		r, err := d.request(ctx, http.MethodGet, "/query?"+params.Encode(), nil)
		if err != nil {
			return nil, err
		}
		var out cloudflareKVResponse
		if err = d.decode(r, &out); err != nil {
			return nil, err
		}
		for _, v := range out.Entries {
			entries = append(entries, dsq.Entry{Key: v.Key, Value: v.Value, Size: len(v.Value)})
		}
		if out.NextCursor == "" {
			break
		}
		if out.NextCursor <= cursor || len(out.Entries) == 0 {
			return nil, fmt.Errorf("per: Cloudflare Durable Object returned a non-advancing query cursor")
		}
		cursor = out.NextCursor
	}
	return dsq.NaiveQueryApply(q, dsq.ResultsWithEntries(q, entries)), nil
}

var _ datastore.Batching = (*CloudflareDatastore)(nil)
var _ datastore.Batch = (*cloudflareDatastoreBatch)(nil)

type CloudflarePersistenceStore struct {
	*IPFSStore
	remote *CloudflareDatastore
}

func (s *CloudflarePersistenceStore) GetPublicBlock(ctx context.Context, cid string) ([]byte, error) {
	return s.remote.getPublicBlock(ctx, cid)
}
func (s *CloudflarePersistenceStore) Capabilities() PersistenceCapabilities {
	return PersistenceCapabilities{AtomicCommitScope: AtomicCommitStore, DurableWrites: true, ContentAddressedBlocks: true, CIDVerification: true, EntityHistoryRecovery: true, OutboxLeasing: true, PrivateBlockIsolation: true, VerifiedBackupRestore: true, AOSDefinitionBlocks: true, EvidenceBlockChecks: true, CapabilityRevocations: true, EntityDAGSync: true, CrossRootAtomicity: true}
}

var _ PersistenceStore = (*CloudflarePersistenceStore)(nil)
