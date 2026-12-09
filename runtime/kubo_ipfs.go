package per

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const maxBitswapBlockSize = 2 << 20

// KuboIPFSClient talks to a PER node's own Kubo daemon. That daemon joins the
// public IPFS network and keeps this node's own local blockstore/pins; it is not
// a third-party pinning provider. Keep the Kubo RPC API private.
type KuboIPFSClient struct {
	baseURL string
	token   string
	client  *http.Client
}

type KuboConfig struct {
	APIURL      string
	BearerToken string
	HTTPClient  *http.Client
}

func NewKuboIPFSClient(config KuboConfig) (*KuboIPFSClient, error) {
	parsed, err := url.Parse(strings.TrimRight(config.APIURL, "/"))
	if err != nil || parsed.Hostname() == "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, ErrInvalidConfig
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return nil, ErrInvalidConfig
	}
	if parsed.Scheme == "http" {
		host := parsed.Hostname()
		ip := net.ParseIP(host)
		if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return nil, fmt.Errorf("%w: non-loopback Kubo RPC requires HTTPS", ErrInvalidConfig)
		}
	} else if config.BearerToken == "" {
		return nil, fmt.Errorf("%w: remote Kubo RPC requires a bearer token", ErrInvalidConfig)
	}
	client := config.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 45 * time.Second}
	}
	return &KuboIPFSClient{baseURL: strings.TrimRight(config.APIURL, "/"), token: config.BearerToken, client: client}, nil
}

func (k *KuboIPFSClient) endpoint(command string, values url.Values) string {
	return k.baseURL + "/api/v0/" + command + "?" + values.Encode()
}

func (k *KuboIPFSClient) request(ctx context.Context, command string, values url.Values, body io.Reader, contentType string) (*http.Response, error) {
	if k == nil || k.client == nil {
		return nil, ErrInvalidConfig
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, k.endpoint(command, values), body)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if k.token != "" {
		req.Header.Set("Authorization", "Bearer "+k.token)
	}
	response, err := k.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("per: Kubo %s request: %w", command, err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		defer response.Body.Close()
		message, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return nil, fmt.Errorf("per: Kubo %s returned HTTP %d: %s", command, response.StatusCode, strings.TrimSpace(string(message)))
	}
	return response, nil
}

type kuboBlockPutResponse struct {
	Key  string \`json:"Key"\`
	Size int    \`json:"Size"\`
}

// PutAndPinBlock imports one CIDv1/raw/SHA-256 block and pins it in this node's
// own Kubo repository. The standard Bitswap block-size ceiling is enforced;
// larger content must be chunked into a DAG before global publication.
func (k *KuboIPFSClient) PutAndPinBlock(ctx context.Context, expectedCID string, content []byte) error {
	if len(content) == 0 || len(content) > maxBitswapBlockSize {
		return fmt.Errorf("%w: global IPFS raw block must be between 1 byte and 2 MiB", ErrInvalidConfig)
	}
	actualCID, err := ContentCID(content)
	if err != nil || actualCID != expectedCID {
		return fmt.Errorf("%w: content does not match expected CID", ErrCorruptRecord)
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "block")
	if err != nil {
		return err
	}
	if _, err := part.Write(content); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	query := url.Values{
		"cid-codec": {"raw"},
		"mhtype":    {"sha2-256"},
		"mhlen":     {"-1"},
		"pin":       {"true"},
	}
	response, err := k.request(ctx, "block/put", query, &body, writer.FormDataContentType())
	if err != nil {
		return err
	}
	defer response.Body.Close()
	var result kuboBlockPutResponse
	if err := json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(&result); err != nil {
		return fmt.Errorf("per: decode Kubo block/put response: %w", err)
	}
	if result.Key != expectedCID {
		return fmt.Errorf("%w: Kubo stored %q, expected %q", ErrCorruptRecord, result.Key, expectedCID)
	}
	return nil
}

// GetBlock retrieves a raw block through Kubo's Bitswap-backed block API and
// independently recomputes the CID before returning bytes.
func (k *KuboIPFSClient) GetBlock(ctx context.Context, contentCID string) ([]byte, error) {
	if _, err := decodeRawCID(contentCID); err != nil {
		return nil, err
	}
	response, err := k.request(ctx, "block/get", url.Values{"arg": {contentCID}}, nil, "")
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	content, err := io.ReadAll(io.LimitReader(response.Body, maxBitswapBlockSize+1))
	if err != nil {
		return nil, err
	}
	if len(content) == 0 || len(content) > maxBitswapBlockSize {
		return nil, ErrCorruptRecord
	}
	actualCID, err := ContentCID(content)
	if err != nil || actualCID != contentCID {
		return nil, fmt.Errorf("%w: Kubo returned bytes that do not match %s", ErrCorruptRecord, contentCID)
	}
	return content, nil
}

func (k *KuboIPFSClient) PinBlock(ctx context.Context, contentCID string) error {
	if _, err := decodeRawCID(contentCID); err != nil {
		return err
	}
	response, err := k.request(ctx, "pin/add", url.Values{"arg": {contentCID}, "recursive": {"false"}}, nil, "")
	if err != nil {
		return err
	}
	return response.Body.Close()
}

func (k *KuboIPFSClient) IsPinned(ctx context.Context, contentCID string) (bool, error) {
	if _, err := decodeRawCID(contentCID); err != nil {
		return false, err
	}
	response, err := k.request(ctx, "pin/ls", url.Values{"arg": {contentCID}, "type": {"all"}}, nil, "")
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not pinned") {
			return false, nil
		}
		return false, err
	}
	defer response.Body.Close()
	var result struct {
		Keys map[string]json.RawMessage \`json:"Keys"\`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&result); err != nil {
		return false, err
	}
	_, ok := result.Keys[contentCID]
	return ok, nil
}

// VerifyPinnedBlock proves that the block is pinned in this node's Kubo
// repository and that locally retrievable bytes still match the CID.
func (k *KuboIPFSClient) VerifyPinnedBlock(ctx context.Context, contentCID string) error {
	pinned, err := k.IsPinned(ctx, contentCID)
	if err != nil {
		return err
	}
	if !pinned {
		return errors.New("per: block is not pinned in this Kubo node")
	}
	_, err = k.GetBlock(ctx, contentCID)
	return err
}
