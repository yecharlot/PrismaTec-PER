package per

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const (
	ContentHTTPPathPrefix       = "/v1/content/"
	contentBlockProtocolVersion = 1
	maxContentBlockBytes        = 16 << 20
	maxContentEnvelopeBody      = 24 << 20
)

type contentBlockPayload struct {
	Version       int       `json:"version"`
	SignerNodeID  NodeID    `json:"signer_node_id"`
	RootCID       RootCID   `json:"root_cid"`
	EntityVersion uint64 `json:"entity_version"`
	ManifestCID ContentManifestCID `json:"manifest_cid"`
	CID ContentCID `json:"cid"`
	Data          []byte    `json:"data"`
}

type signedContentBlock struct {
	Version int `json:"version"`
	SignerNodeID NodeID `json:"signer_node_id"`
	RootCID RootCID `json:"root_cid"`
	EntityVersion uint64 `json:"entity_version"`
	ManifestCID ContentManifestCID `json:"manifest_cid"`
	CID ContentCID `json:"cid"`
	Data []byte `json:"data"`
	Signature []byte `json:"signature"`
}

func (p contentBlockPayload) signingBytes() ([]byte, error) {
	return json.Marshal(p)
}

func contentBlockURL(base string, root RootCID, version uint64, manifestCID ContentManifestCID, cid ContentCID) (string, error) {
	parsed, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	if parsed.Scheme == "" || parsed.Host == "" || root == "" || manifestCID == "" || cid == "" {
		return "", ErrInvalidConfig
	}
	parsed.Path = ContentHTTPPathPrefix + string(cid)
	parsed.RawPath = ""
	query := url.Values{}
	query.Set("root_cid", string(root))
	query.Set("entity_version", strconv.FormatUint(version, 10))
	query.Set("manifest_cid", string(manifestCID))
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func parseContentBlockRequest(request *http.Request) (RootCID, uint64, ContentManifestCID, ContentCID, error) {
	suffix := strings.TrimPrefix(request.URL.Path, ContentHTTPPathPrefix)
	if suffix == "" || strings.Contains(suffix, "/") || !validRawSHA256CID(suffix) {
		return "", 0, "", "", ErrInvalidContentManifest
	}
	query := request.URL.Query()
	if len(query) != 3 || len(query["root_cid"]) != 1 || len(query["entity_version"]) != 1 || len(query["manifest_cid"]) != 1 {
		return "", 0, "", "", ErrInvalidContentManifest
	}
	root := RootCID(query.Get("root_cid"))
	version, err := strconv.ParseUint(query.Get("entity_version"), 10, 64)
	manifestCID := ContentManifestCID(query.Get("manifest_cid"))
	if err != nil || root == "" || !validRawSHA256CID(string(manifestCID)) {
		return "", 0, "", "", ErrInvalidContentManifest
	}
	return root, version, manifestCID, ContentCID(suffix), nil
}

func (r *HTTPReplicator) replicateContentForRecord(ctx context.Context, record Record) error {
	manifestCID := record.Evidence.ContentManifestCID
	if manifestCID == "" {
		return nil
	}
	if r.contentStore == nil {
		return ErrContentStoreRequired
	}
	manifest, err := loadVerifiedContentManifest(ctx, r.contentStore, record.Identity.RootCID, record.Snapshot.Version, manifestCID)
	if err != nil {
		return err
	}

	blockCIDs := make([]ContentCID, 0, len(manifest.Entries)+1)
	blockCIDs = append(blockCIDs, ContentCID(manifestCID))
	for _, entry := range manifest.Entries {
		blockCIDs = append(blockCIDs, ContentCID(entry.CID))
	}
	seen := make(map[ContentCID]struct{}, len(blockCIDs))
	for _, cid := range blockCIDs {
		if _, ok := seen[cid]; ok {
			continue
		}
		seen[cid] = struct{}{}
		data, err := r.contentStore.Get(ctx, cid)
		if err != nil {
			return fmt.Errorf("read content block %s: %w", cid, err)
		}
		if len(data) == 0 || len(data) > maxContentBlockBytes || rawSHA256CID(data) != string(cid) {
			return ErrInvalidContentManifest
		}
		payload := contentBlockPayload{
			Version: contentBlockProtocolVersion, SignerNodeID: r.signer,
			RootCID: record.Identity.RootCID, EntityVersion: record.Snapshot.Version,
			ManifestCID: manifestCID, CID: cid, Data: data,
		}
		signingBytes, err := payload.signingBytes()
		if err != nil {
			return err
		}
		envelope := signedContentBlock{
			Version: payload.Version, SignerNodeID: payload.SignerNodeID,
			RootCID: payload.RootCID, EntityVersion: payload.EntityVersion,
			ManifestCID: payload.ManifestCID, CID: payload.CID, Data: payload.Data,
			Signature: ed25519.Sign(r.privateKey, signingBytes),
		}
		body, err := json.Marshal(envelope)
		if err != nil {
			return err
		}
		if len(body) > maxContentEnvelopeBody {
			return ErrInvalidContentManifest
		}
		endpoint, err := contentBlockURL(r.endpoint, record.Identity.RootCID, record.Snapshot.Version, manifestCID, cid)
		if err != nil {
			return err
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return err
		}
		request.Header.Set("Content-Type", "application/json")
		response, err := r.client.Do(request)
		if err != nil {
			return err
		}
		responseBody, readErr := io.ReadAll(io.LimitReader(response.Body, 4096))
		closeErr := response.Body.Close()
		if readErr != nil {
			return readErr
		}
		if closeErr != nil {
			return closeErr
		}
		if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
			return fmt.Errorf("content replication returned HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(responseBody)))
		}
	}
	return nil
}

func validateIncomingContentBlock(ctx context.Context, store ContentBlockStore, root RootCID, version uint64, manifestCID ContentManifestCID, cid ContentCID, data []byte) error {
	if store == nil || root == "" || manifestCID == "" || len(data) == 0 || rawSHA256CID(data) != string(cid) { return ErrInvalidContentManifest }
	if ContentCID(manifestCID) == cid {
		manifest, err := DecodeContentManifest(data); if err != nil || manifest.RootCID != root || manifest.EntityVersion != version { return ErrInvalidContentManifest }
		calculated, err := manifest.CID(); if err != nil || calculated != manifestCID { return ErrInvalidContentManifest }; return nil
	}
	manifestData, err := store.Get(ctx, ContentCID(manifestCID)); if err != nil { return fmt.Errorf("%w: manifest block must arrive before its content blocks", ErrInvalidContentManifest) }
	manifest, err := DecodeContentManifest(manifestData); if err != nil || manifest.RootCID != root || manifest.EntityVersion != version { return ErrInvalidContentManifest }
	calculated, err := manifest.CID(); if err != nil || calculated != manifestCID { return ErrInvalidContentManifest }
	for _, entry := range manifest.Entries { if ContentCID(entry.CID) == cid && entry.Size == uint64(len(data)) { return nil } }
	return ErrInvalidContentManifest
}
func (receiver *HTTPRecordReceiver) ensureRecordContent(ctx context.Context, record Record) error {
	if record.Evidence.ContentManifestCID == "" {
		return nil
	}
	if receiver.contentStore == nil {
		return ErrContentStoreRequired
	}
	_, err := loadVerifiedContentManifest(ctx, receiver.contentStore, record.Identity.RootCID, record.Snapshot.Version, record.Evidence.ContentManifestCID)
	return err
}

func (receiver *HTTPRecordReceiver) serveContentBlock(writer http.ResponseWriter, request *http.Request) {
	switch request.Method {
	case http.MethodPost:
		receiver.receiveContentBlock(writer, request)
	case http.MethodGet:
		receiver.serveContentBlockRead(writer, request)
	default:
		writer.Header().Set("Allow", "GET, POST")
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (receiver *HTTPRecordReceiver) receiveContentBlock(writer http.ResponseWriter, request *http.Request) {
	if receiver.contentStore == nil {
		http.Error(writer, ErrContentStoreRequired.Error(), http.StatusServiceUnavailable)
		return
	}
	if mediaType, _, err := mime.ParseMediaType(request.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		http.Error(writer, "unsupported content type", http.StatusUnsupportedMediaType)
		return
	}
	root, version, manifestCID, cid, err := parseContentBlockRequest(request)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	request.Body = http.MaxBytesReader(writer, request.Body, maxContentEnvelopeBody)
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	var envelope signedContentBlock
	if err := decoder.Decode(&envelope); err != nil {
		http.Error(writer, "invalid content block envelope", http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		http.Error(writer, "trailing content block data", http.StatusBadRequest)
		return
	}
	if envelope.Version != contentBlockProtocolVersion || envelope.SignerNodeID == "" ||
		envelope.RootCID != root || envelope.EntityVersion != version || envelope.ManifestCID != manifestCID || envelope.CID != cid ||
		len(envelope.Data) == 0 || len(envelope.Data) > maxContentBlockBytes ||
		!validRawSHA256CID(string(envelope.CID)) || rawSHA256CID(envelope.Data) != string(envelope.CID) {
		http.Error(writer, ErrInvalidContentManifest.Error(), http.StatusUnprocessableEntity)
		return
	}
	publicKey := receiver.trusted[envelope.SignerNodeID]
	if len(publicKey) != ed25519.PublicKeySize {
		http.Error(writer, ErrInvalidContentSignature.Error(), http.StatusUnauthorized)
		return
	}
	payload := contentBlockPayload{
		Version: envelope.Version, SignerNodeID: envelope.SignerNodeID,
		RootCID: envelope.RootCID, EntityVersion: envelope.EntityVersion,
		ManifestCID: envelope.ManifestCID, CID: envelope.CID, Data: envelope.Data,
	}
	signingBytes, err := payload.signingBytes()
	if err != nil || !ed25519.Verify(publicKey, signingBytes, envelope.Signature) {
		http.Error(writer, ErrInvalidContentSignature.Error(), http.StatusUnauthorized)
		return
	}

	receiver.mu.Lock()
	defer receiver.mu.Unlock()
	history, err := receiver.store.Load(request.Context(), root)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusInternalServerError)
		return
	}
	if len(history) == 0 {
		if version != 0 {
			http.Error(writer, "content block has no matching entity genesis", http.StatusConflict)
			return
		}
	} else {
		last := history[len(history)-1]
		switch {
		case version > last.Snapshot.Version+1:
			http.Error(writer, "content block version is ahead of entity history", http.StatusConflict)
			return
		case version == last.Snapshot.Version+1 && envelope.SignerNodeID != last.Identity.NodeID:
			http.Error(writer, ErrInvalidContentSignature.Error(), http.StatusUnauthorized)
			return
		case version <= last.Snapshot.Version:
			if !contentBlockReferenced(request.Context(), receiver.contentStore, history, version, manifestCID, cid) {
				http.Error(writer, "content block is not referenced by the requested entity version", http.StatusConflict)
				return
			}
		}
	}
	if err := validateIncomingContentBlock(request.Context(), receiver.contentStore, root, version, manifestCID, cid, envelope.Data); err != nil {
		http.Error(writer, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	storedCID, err := receiver.contentStore.Put(request.Context(), envelope.Data)
	if err != nil || storedCID != cid {
		http.Error(writer, ErrInvalidContentManifest.Error(), http.StatusUnprocessableEntity)
		return
	}
	stored, err := receiver.contentStore.Get(request.Context(), cid)
	if err != nil || !bytes.Equal(stored, envelope.Data) {
		http.Error(writer, ErrInvalidContentManifest.Error(), http.StatusUnprocessableEntity)
		return
	}
	writer.WriteHeader(http.StatusCreated)
}

func contentBlockReferenced(ctx context.Context, store ContentBlockStore, history []Record, version uint64, manifestCID ContentManifestCID, cid ContentCID) bool {
	for _, record := range history {
		if record.Snapshot.Version != version || record.Evidence.ContentManifestCID != manifestCID {
			continue
		}
		manifestBlockCID := ContentCID(record.Evidence.ContentManifestCID)
		if manifestBlockCID == cid {
			return true
		}
		data, err := store.Get(ctx, manifestBlockCID)
		if err != nil {
			return false
		}
		manifest, err := DecodeContentManifest(data)
		manifestCIDValue, cidErr := manifest.CID()
		if err != nil || cidErr != nil || manifestCIDValue != manifestCID || manifest.RootCID != record.Identity.RootCID || manifest.EntityVersion != version {
			return false
		}
		for _, entry := range manifest.Entries {
			if ContentCID(entry.CID) == cid {
				return true
			}
		}
	}
	return false
}

func (receiver *HTTPRecordReceiver) serveContentBlockRead(writer http.ResponseWriter, request *http.Request) {
	if receiver.contentStore == nil || receiver.nodeID == "" || len(receiver.privateKey) != ed25519.PrivateKeySize {
		http.Error(writer, "content read service is not configured", http.StatusServiceUnavailable)
		return
	}
	root, version, manifestCID, cid, err := parseContentBlockRequest(request)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	receiver.mu.Lock()
	defer receiver.mu.Unlock()
	history, err := receiver.store.Load(request.Context(), root)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusInternalServerError)
		return
	}
	var selected *Record
	for i := range history {
		if history[i].Snapshot.Version == version {
			selected = &history[i]
			break
		}
	}
	if selected == nil || selected.Evidence.ContentManifestCID == "" || selected.Evidence.ContentManifestCID != manifestCID {
		http.Error(writer, "content version not found", http.StatusNotFound)
		return
	}
	if err := receiver.ensureRecordContent(request.Context(), *selected); err != nil {
		http.Error(writer, err.Error(), http.StatusServiceUnavailable)
		return
	}
	manifest, err := loadVerifiedContentManifest(request.Context(), receiver.contentStore, root, version, selected.Evidence.ContentManifestCID)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusServiceUnavailable)
		return
	}
	referenced := ContentCID(selected.Evidence.ContentManifestCID) == cid
	for _, entry := range manifest.Entries {
		if ContentCID(entry.CID) == cid {
			referenced = true
			break
		}
	}
	if !referenced {
		http.Error(writer, "content block is not part of this entity version", http.StatusNotFound)
		return
	}
	data, err := receiver.contentStore.Get(request.Context(), cid)
	if err != nil || len(data) > maxContentBlockBytes || rawSHA256CID(data) != string(cid) {
		http.Error(writer, ErrInvalidContentManifest.Error(), http.StatusServiceUnavailable)
		return
	}
	payload := contentBlockPayload{
		Version: contentBlockProtocolVersion, SignerNodeID: receiver.nodeID,
		RootCID: root, EntityVersion: version, ManifestCID: manifestCID, CID: cid, Data: data,
	}
	signingBytes, err := payload.signingBytes()
	if err != nil {
		http.Error(writer, err.Error(), http.StatusInternalServerError)
		return
	}
	envelope := signedContentBlock{
		Version: payload.Version, SignerNodeID: payload.SignerNodeID,
		RootCID: payload.RootCID, EntityVersion: payload.EntityVersion,
		ManifestCID: payload.ManifestCID, CID: payload.CID, Data: payload.Data,
		Signature: ed25519.Sign(receiver.privateKey, signingBytes),
	}
	body, err := json.Marshal(envelope)
	if err != nil || len(body) > maxContentEnvelopeBody {
		http.Error(writer, ErrInvalidContentManifest.Error(), http.StatusInternalServerError)
		return
	}
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(http.StatusOK)
	_, _ = writer.Write(body)
}

func (s *HTTPHistorySynchronizer) syncHistoryContent(ctx context.Context, root RootCID, records []Record) error {
	hasContent := false
	for _, record := range records {
		if record.Evidence.ContentManifestCID != "" {
			hasContent = true
			break
		}
	}
	if !hasContent {
		return nil
	}
	if s.contentStore == nil {
		return ErrContentStoreRequired
	}
	seenManifests := make(map[ContentManifestCID]struct{})
	seenBlocks := make(map[ContentCID]struct{})
	for _, record := range records {
		manifestCID := record.Evidence.ContentManifestCID
		if manifestCID == "" {
			continue
		}
		if _, ok := seenManifests[manifestCID]; ok {
			continue
		}
		seenManifests[manifestCID] = struct{}{}
		manifestData, err := s.ensureLocalContentBlock(ctx, root, record.Snapshot.Version, manifestCID, ContentCID(manifestCID), seenBlocks)
		if err != nil {
			return err
		}
		manifest, err := DecodeContentManifest(manifestData)
		if err != nil || manifest.RootCID != root || manifest.EntityVersion != record.Snapshot.Version {
			return ErrInvalidContentManifest
		}
		manifestCIDValue, cidErr := manifest.CID()
		if cidErr != nil || manifestCIDValue != manifestCID {
			return ErrInvalidContentManifest
		}
		for _, entry := range manifest.Entries {
			if _, err := s.ensureLocalContentBlock(ctx, root, record.Snapshot.Version, manifestCID, ContentCID(entry.CID), seenBlocks); err != nil {
				return err
			}
		}
		if _, err := loadVerifiedContentManifest(ctx, s.contentStore, root, record.Snapshot.Version, manifestCID); err != nil {
			return err
		}
	}
	return nil
}

func (s *HTTPHistorySynchronizer) ensureLocalContentBlock(ctx context.Context, root RootCID, version uint64, manifestCID ContentManifestCID, cid ContentCID, seen map[ContentCID]struct{}) ([]byte, error) {
	if _, ok := seen[cid]; ok {
		return s.contentStore.Get(ctx, cid)
	}
	seen[cid] = struct{}{}
	if data, err := s.contentStore.Get(ctx, cid); err == nil {
		if len(data) > 0 && len(data) <= maxContentBlockBytes && rawSHA256CID(data) == string(cid) {
			return data, nil
		}
		return nil, ErrInvalidContentManifest
	}
	endpoint, err := contentBlockURL(s.endpoint, root, version, manifestCID, cid)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	response, err := s.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("content history fetch returned HTTP %d", response.StatusCode)
	}
	if mediaType := response.Header.Get("Content-Type"); !strings.HasPrefix(mediaType, "application/json") {
		return nil, ErrInvalidContentManifest
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxContentEnvelopeBody+1))
	if err != nil || len(body) > maxContentEnvelopeBody {
		return nil, ErrInvalidContentManifest
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var envelope signedContentBlock
	if err := decoder.Decode(&envelope); err != nil {
		return nil, ErrInvalidContentManifest
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, ErrInvalidContentManifest
	}
	if envelope.Version != contentBlockProtocolVersion || envelope.SignerNodeID != s.source ||
		envelope.RootCID != root || envelope.EntityVersion != version || envelope.ManifestCID != manifestCID || envelope.CID != cid ||
		len(envelope.Data) == 0 || len(envelope.Data) > maxContentBlockBytes ||
		rawSHA256CID(envelope.Data) != string(cid) {
		return nil, ErrInvalidContentManifest
	}
	payload := contentBlockPayload{
		Version: envelope.Version, SignerNodeID: envelope.SignerNodeID,
		RootCID: envelope.RootCID, EntityVersion: envelope.EntityVersion,
		ManifestCID: envelope.ManifestCID, CID: envelope.CID, Data: envelope.Data,
	}
	signingBytes, err := payload.signingBytes()
	if err != nil || !ed25519.Verify(s.publicKey, signingBytes, envelope.Signature) {
		return nil, ErrInvalidContentSignature
	}
	storedCID, err := s.contentStore.Put(ctx, envelope.Data)
	if err != nil || storedCID != cid {
		return nil, ErrInvalidContentManifest
	}
	stored, err := s.contentStore.Get(ctx, cid)
	if err != nil || !bytes.Equal(stored, envelope.Data) {
		return nil, ErrInvalidContentManifest
	}
	return stored, nil
}
