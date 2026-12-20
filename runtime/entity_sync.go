package per

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"time"

	datastore "github.com/ipfs/go-datastore"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
	"github.com/libp2p/go-libp2p/core/routing"
)

const (
	entityManifestProtocol protocol.ID = "/prismatec-per/entity-manifest/1.0.0"
	maxManifestSize                    = 1 << 20
)

type EntityManifest struct {
	SchemaVersion int     `json:"schema_version"`
	RootCID       RootCID `json:"root_cid"`
	Version       uint64  `json:"version"`
	HeadCommitCID string  `json:"head_commit_cid"`
	EvidenceHash  string  `json:"evidence_hash"`
	SignerPeerID  string  `json:"signer_peer_id"`
	Signature     []byte  `json:"signature"`
}

type entityManifestSigningPayload struct {
	SchemaVersion int     `json:"schema_version"`
	RootCID       RootCID `json:"root_cid"`
	Version       uint64  `json:"version"`
	HeadCommitCID string  `json:"head_commit_cid"`
	EvidenceHash  string  `json:"evidence_hash"`
	SignerPeerID  string  `json:"signer_peer_id"`
}

func manifestSigningBytes(manifest EntityManifest) ([]byte, error) {
	return json.Marshal(entityManifestSigningPayload{
		SchemaVersion: manifest.SchemaVersion,
		RootCID:       manifest.RootCID,
		Version:       manifest.Version,
		HeadCommitCID: manifest.HeadCommitCID,
		EvidenceHash:  manifest.EvidenceHash,
		SignerPeerID:  manifest.SignerPeerID,
	})
}

func (x *EntitySync) signManifest(manifest *EntityManifest) error {
	if manifest == nil {
		return ErrInvalidConfig
	}
	privateKey := x.host.Peerstore().PrivKey(x.host.ID())
	if privateKey == nil {
		return fmt.Errorf("per: host identity private key unavailable")
	}
	manifest.SignerPeerID = x.host.ID().String()
	payload, err := manifestSigningBytes(*manifest)
	if err != nil {
		return err
	}
	signature, err := privateKey.Sign(payload)
	if err != nil {
		return fmt.Errorf("per: sign entity manifest: %w", err)
	}
	manifest.Signature = signature
	return nil
}

func (x *EntitySync) verifyManifest(manifest EntityManifest, provider peer.ID) error {
	if provider == "" || manifest.SignerPeerID != provider.String() || len(manifest.Signature) == 0 {
		return ErrCorruptRecord
	}
	publicKey := x.host.Peerstore().PubKey(provider)
	if publicKey == nil {
		return fmt.Errorf("%w: provider public key unavailable", ErrCorruptRecord)
	}
	payload, err := manifestSigningBytes(manifest)
	if err != nil {
		return err
	}
	valid, err := publicKey.Verify(payload, manifest.Signature)
	if err != nil || !valid {
		return fmt.Errorf("%w: entity manifest signature verification failed", ErrCorruptRecord)
	}
	return nil
}

type PublicBlockFetcher interface {
	GetBlock(context.Context, string) ([]byte, error)
}

type EntitySync struct {
	store              EntitySyncPersistence
	host               host.Host
	routing            routing.ContentRouting
	exchange           *PeerBlockExchange
	authorizer         CustodyAuthorizer
	publicBlockFetcher PublicBlockFetcher
}

// NewEntitySync creates a transport that can publish entities. SyncEntity fails closed
// until a separate CustodyAuthorizer is configured with NewEntitySyncWithCustodyAuthorizer.
func NewEntitySync(store EntitySyncPersistence, h host.Host, contentRouting routing.ContentRouting) (*EntitySync, error) {
	return newEntitySync(store, h, contentRouting, nil)
}

// NewEntitySyncWithCustodyAuthorizer requires an explicit policy before a
// discovered provider can be used to recover an entity.
func NewEntitySyncWithCustodyAuthorizer(store EntitySyncPersistence, h host.Host, contentRouting routing.ContentRouting, authorizer CustodyAuthorizer) (*EntitySync, error) {
	if authorizer == nil {
		return nil, ErrInvalidConfig
	}
	return newEntitySync(store, h, contentRouting, authorizer)
}

// NewEntitySyncWithCustodyAuthorizerAndPublicBlockFetcher composes entity-DAG
// recovery with an already configured public block fetcher. The caller owns and
// starts the fetcher; this constructor does not change host handler ownership.
func NewEntitySyncWithCustodyAuthorizerAndPublicBlockFetcher(
	store EntitySyncPersistence,
	h host.Host,
	contentRouting routing.ContentRouting,
	authorizer CustodyAuthorizer,
	fetcher PublicBlockFetcher,
) (*EntitySync, error) {
	if authorizer == nil {
		return nil, ErrInvalidConfig
	}
	syncer, err := newEntitySync(store, h, contentRouting, authorizer)
	if err != nil {
		return nil, err
	}
	syncer.publicBlockFetcher = fetcher
	return syncer, nil
}

// NewEntitySyncWithNativeBitswap wires the public IPFS DHT provider routing
// and native Bitswap fetcher into atomic entity-DAG recovery. The supplied
// engine is started here but remains caller-owned; close it after synchronization
// has stopped. PER peer block exchange remains the fallback path.
func NewEntitySyncWithNativeBitswap(
	store EntitySyncPersistence,
	h host.Host,
	contentRouting routing.ContentRouting,
	authorizer CustodyAuthorizer,
	engine *NativeBitswapEngine,
) (*EntitySync, error) {
	ipfsStore, ok := store.(*IPFSStore)
	if !ok || h == nil || contentRouting == nil || authorizer == nil || engine == nil ||
		engine.host == nil || engine.host.ID() != h.ID() || engine.store != ipfsStore {
		return nil, ErrInvalidConfig
	}
	intelligence, err := NewCommunicationIntelligence(h, contentRouting)
	if err != nil {
		return nil, err
	}
	fetcher, err := NewNativeBitswapFetcher(engine, intelligence.ProbePublicCID)
	if err != nil {
		return nil, err
	}
	if err := engine.Start(); err != nil {
		return nil, err
	}
	syncer, err := newEntitySync(store, h, contentRouting, authorizer)
	if err != nil {
		_ = engine.Close()
		return nil, err
	}
	syncer.publicBlockFetcher = fetcher
	return syncer, nil
}

// FetchBlockFromPeer fetches a public content block from the exact PeerID
// selected by the caller, bypassing provider-record discovery.
func (x *EntitySync) FetchBlockFromPeer(ctx context.Context, providerID peer.ID, contentCID string) ([]byte, error) {
	if x == nil || x.exchange == nil {
		return nil, ErrInvalidConfig
	}
	return x.exchange.FetchBlockFromPeer(ctx, providerID, contentCID)
}

func newEntitySync(store EntitySyncPersistence, h host.Host, contentRouting routing.ContentRouting, authorizer CustodyAuthorizer) (*EntitySync, error) {
	if store == nil || h == nil || contentRouting == nil {
		return nil, ErrInvalidConfig
	}
	exchange, err := NewPeerBlockExchange(store, h, contentRouting)
	if err != nil {
		return nil, err
	}
	syncer := &EntitySync{store: store, host: h, routing: contentRouting, exchange: exchange, authorizer: authorizer}
	h.SetStreamHandler(entityManifestProtocol, syncer.handleManifestRequest)
	return syncer, nil
}

func rootLocatorCID(root RootCID) (string, error) {
	if root == "" {
		return "", ErrInvalidConfig
	}
	return ContentCID([]byte("prismatec-per/root-locator/v1:" + string(root)))
}

func (s *IPFSStore) EntityManifest(ctx context.Context, root RootCID) (EntityManifest, error) {
	if err := ctx.Err(); err != nil {
		return EntityManifest{}, err
	}
	// Keep the head pointer, commit chain and head record on one local snapshot.
	s.mu.Lock()
	defer s.mu.Unlock()

	head, err := s.loadHead(ctx, root)
	if err != nil {
		return EntityManifest{}, err
	}
	if head == "" {
		return EntityManifest{}, datastore.ErrNotFound
	}
	commits, err := s.loadCommits(ctx, root)
	if err != nil {
		return EntityManifest{}, err
	}
	if len(commits) == 0 {
		return EntityManifest{}, ErrCorruptRecord
	}
	_, _, err = s.loadRecordAndMessage(ctx, commits[0])
	if err != nil {
		return EntityManifest{}, err
	}
	recordBytes, err := s.getBlock(ctx, commits[0].ContentCID)
	if err != nil {
		return EntityManifest{}, err
	}
	var record Record
	if err := json.Unmarshal(recordBytes, &record); err != nil {
		return EntityManifest{}, fmt.Errorf("%w: decode manifest head record: %v", ErrCorruptRecord, err)
	}
	return EntityManifest{
		SchemaVersion: ipfsStoreSchema,
		RootCID:       root,
		Version:       commits[0].Version,
		HeadCommitCID: head,
		EvidenceHash:  record.Evidence.Hash,
	}, nil
}

func validateOutboxEnvelope(record Record, message OutboxMessage, root RootCID, version uint64) error {
	if message.RootCID != root || message.Sequence != version ||
		message.TransitionID != record.Evidence.TransitionID ||
		message.ID != outboxMessageID(root, message.TransitionID) {
		return ErrCorruptRecord
	}
	if err := verifyRecord(message.Record); err != nil {
		return ErrCorruptRecord
	}
	recordBytes, err := json.Marshal(record)
	if err != nil {
		return err
	}
	envelopeRecordBytes, err := json.Marshal(message.Record)
	if err != nil {
		return err
	}
	if !bytes.Equal(recordBytes, envelopeRecordBytes) {
		return ErrCorruptRecord
	}
	return nil
}

func registerOutboxIndex(index map[string]string, messageID, outboxCID string) error {
	if messageID == "" || outboxCID == "" {
		return ErrCorruptRecord
	}
	if _, exists := index[messageID]; exists {
		return ErrCorruptRecord
	}
	index[messageID] = outboxCID
	return nil
}

// ProvideEntity publishes the current head locator and every immutable block
// reachable from the entity commit chain. RootCID remains stable across versions.
func (x *EntitySync) ProvideEntity(ctx context.Context, root RootCID) error {
	manifest, err := x.store.EntityManifest(ctx, root)
	if err != nil {
		return err
	}
	if err := x.signManifest(&manifest); err != nil {
		return err
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	manifestCID, err := x.store.PutBlock(ctx, manifestBytes)
	if err != nil {
		return err
	}
	if err := x.announce(ctx, manifestCID); err != nil {
		return err
	}
	current := manifest.HeadCommitCID
	for current != "" {
		payload, err := x.store.GetBlock(ctx, current)
		if err != nil {
			return err
		}
		var commit entityCommit
		if err := json.Unmarshal(payload, &commit); err != nil {
			return ErrCorruptRecord
		}
		dependencies := []string{current, commit.ContentCID, commit.OutboxCID}
		dependencies = append(dependencies, commit.CognitiveCIDs...)
		if commit.AOSDefinitionCID != "" {
			dependencies = append(dependencies, commit.AOSDefinitionCID)
		}
		for _, blockCID := range dependencies {
			if err := x.announce(ctx, blockCID); err != nil {
				return err
			}
		}
		current = commit.PreviousCommitCID
	}
	// Publish the stable discovery key last so a newly discovering peer is
	// more likely to see a complete, already-announced DAG.
	locatorBytes := []byte("prismatec-per/root-locator/v1:" + string(root))
	locatorCID, err := x.store.PutBlock(ctx, locatorBytes)
	if err != nil {
		return err
	}
	if err := x.announce(ctx, locatorCID); err != nil {
		return err
	}
	return nil
}

func (x *EntitySync) announce(ctx context.Context, blockCID string) error {
	if blockCID == "" {
		return ErrCorruptRecord
	}
	return x.exchange.ProvideBlock(ctx, blockCID)
}

func (x *EntitySync) handleManifestRequest(stream network.Stream) {
	defer stream.Close()
	_ = stream.SetDeadline(time.Now().Add(exchangeTimeout))
	var size uint16
	if err := binary.Read(stream, binary.BigEndian, &size); err != nil || size == 0 || size > 1024 {
		_ = writeExchangeError(stream)
		return
	}
	rootBytes := make([]byte, size)
	if _, err := io.ReadFull(stream, rootBytes); err != nil {
		_ = writeExchangeError(stream)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), exchangeTimeout)
	defer cancel()
	manifest, err := x.store.EntityManifest(ctx, RootCID(rootBytes))
	if err != nil {
		_ = writeExchangeError(stream)
		return
	}
	if err := x.signManifest(&manifest); err != nil {
		_ = writeExchangeError(stream)
		return
	}
	payload, err := json.Marshal(manifest)
	if err != nil || len(payload) > maxManifestSize {
		_ = writeExchangeError(stream)
		return
	}
	if _, err := stream.Write([]byte{0}); err != nil {
		return
	}
	if err := binary.Write(stream, binary.BigEndian, uint32(len(payload))); err != nil {
		return
	}
	_, _ = stream.Write(payload)
}

func (x *EntitySync) requestManifest(ctx context.Context, provider peer.AddrInfo, root RootCID) ([]byte, error) {
	requestCtx, cancel := context.WithTimeout(ctx, exchangeTimeout)
	defer cancel()
	if err := x.host.Connect(requestCtx, provider); err != nil {
		return nil, err
	}
	stream, err := x.host.NewStream(requestCtx, provider.ID, entityManifestProtocol)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	_ = stream.SetDeadline(time.Now().Add(exchangeTimeout))
	rootBytes := []byte(root)
	if len(rootBytes) == 0 || len(rootBytes) > 1024 {
		return nil, ErrInvalidConfig
	}
	if err := binary.Write(stream, binary.BigEndian, uint16(len(rootBytes))); err != nil {
		return nil, err
	}
	if _, err := stream.Write(rootBytes); err != nil {
		return nil, err
	}
	status := []byte{1}
	if _, err := io.ReadFull(stream, status); err != nil {
		return nil, err
	}
	if status[0] != 0 {
		return nil, datastore.ErrNotFound
	}
	var size uint32
	if err := binary.Read(stream, binary.BigEndian, &size); err != nil {
		return nil, err
	}
	if size == 0 || size > maxManifestSize {
		return nil, ErrCorruptRecord
	}
	payload := make([]byte, size)
	_, err = io.ReadFull(stream, payload)
	return payload, err
}

// SyncEntity discovers a custodian by stable RootCID, fetches the latest manifest
// and its complete commit/content/outbox DAG, validates the whole chain, then installs
// it with one local Pebble batch. No partial entity head becomes visible.
func (x *EntitySync) SyncEntity(ctx context.Context, root RootCID) (EntityManifest, error) {
	// A valid self-signature proves which peer published the manifest; it does
	// not establish custody authority. Publishing remains available without a
	// policy, but every synchronization must have an explicit local trust rule.
	if x.authorizer == nil {
		return EntityManifest{}, fmt.Errorf("%w: explicit custody authorizer is required", ErrCustodyUnauthorized)
	}
	locatorCID, err := rootLocatorCID(root)
	if err != nil {
		return EntityManifest{}, err
	}
	locator, err := decodeRawCID(locatorCID)
	if err != nil {
		return EntityManifest{}, err
	}
	providers := x.routing.FindProvidersAsync(ctx, locator, 0)
	type candidate struct {
		provider peer.AddrInfo
		manifest EntityManifest
	}
	var candidates []candidate
	var lastErr error
	for provider := range providers {
		if err := ctx.Err(); err != nil {
			return EntityManifest{}, err
		}
		if provider.ID == "" || provider.ID == x.host.ID() {
			continue
		}
		manifestBytes, fetchErr := x.requestManifest(ctx, provider, root)
		if fetchErr != nil {
			lastErr = fetchErr
			continue
		}
		var manifest EntityManifest
		if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
			lastErr = fmt.Errorf("%w: decode remote entity manifest: %v", ErrCorruptRecord, err)
			continue
		}
		if manifest.SchemaVersion != ipfsStoreSchema || manifest.RootCID != root ||
			manifest.Version == 0 || manifest.HeadCommitCID == "" || manifest.EvidenceHash == "" {
			lastErr = ErrCorruptRecord
			continue
		}
		if err := x.verifyManifest(manifest, provider.ID); err != nil {
			lastErr = err
			continue
		}
		if x.authorizer != nil {
			if err := x.authorizer.AuthorizeCustody(ctx, root, provider.ID); err != nil {
				lastErr = err
				continue
			}
		}
		candidates = append(candidates, candidate{provider: provider, manifest: manifest})
	}
	if len(candidates) == 0 {
		if lastErr != nil {
			return EntityManifest{}, lastErr
		}
		return EntityManifest{}, datastore.ErrNotFound
	}
	// Prefer the highest advertised sequence. Two different heads at the same
	// sequence are equivocation, not a tie to resolve arbitrarily.
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].manifest.Version > candidates[j].manifest.Version
	})
	for i := 1; i < len(candidates); i++ {
		if candidates[i].manifest.Version == candidates[0].manifest.Version &&
			(candidates[i].manifest.HeadCommitCID != candidates[0].manifest.HeadCommitCID ||
				candidates[i].manifest.EvidenceHash != candidates[0].manifest.EvidenceHash) {
			return EntityManifest{}, ErrCorruptRecord
		}
	}
	for _, candidate := range candidates {
		blocks, fetchErr := x.fetchEntityDAG(ctx, candidate.manifest, candidate.provider)
		if fetchErr != nil {
			lastErr = fetchErr
			continue
		}
		if err := x.store.InstallEntityDAG(ctx, candidate.manifest, blocks); err != nil {
			lastErr = err
			continue
		}
		return candidate.manifest, nil
	}
	if lastErr != nil {
		return EntityManifest{}, lastErr
	}
	return EntityManifest{}, datastore.ErrNotFound
}

func (x *EntitySync) fetchEntityDAG(ctx context.Context, manifest EntityManifest, provider peer.AddrInfo) (map[string][]byte, error) {
	blocks := make(map[string][]byte)
	current := manifest.HeadCommitCID
	expected := manifest.Version
	for current != "" {
		if _, exists := blocks[current]; exists {
			return nil, fmt.Errorf("%w: commit cycle", ErrCorruptRecord)
		}
		payload, err := x.fetchBlockFromProvider(ctx, provider, current)
		if err != nil {
			return nil, err
		}
		blocks[current] = payload
		var commit entityCommit
		if err := json.Unmarshal(payload, &commit); err != nil {
			return nil, fmt.Errorf("%w: decode remote commit: %v", ErrCorruptRecord, err)
		}
		if commit.SchemaVersion != ipfsStoreSchema || commit.RootCID != manifest.RootCID ||
			commit.Version != expected || commit.ContentCID == "" || commit.OutboxCID == "" {
			return nil, ErrCorruptRecord
		}
		dependencies := []string{commit.ContentCID, commit.OutboxCID}
		dependencies = append(dependencies, commit.CognitiveCIDs...)
		if commit.AOSDefinitionCID != "" {
			dependencies = append(dependencies, commit.AOSDefinitionCID)
		}
		for _, dependency := range dependencies {
			content, err := x.fetchBlockFromProvider(ctx, provider, dependency)
			if err != nil {
				return nil, err
			}
			blocks[dependency] = content
		}
		if expected == 1 {
			if commit.PreviousCommitCID != "" {
				return nil, ErrCorruptRecord
			}
			current = ""
		} else {
			if commit.PreviousCommitCID == "" {
				return nil, ErrCorruptRecord
			}
			current = commit.PreviousCommitCID
			expected--
		}
	}
	return blocks, nil
}

func (x *EntitySync) fetchBlockFromProvider(ctx context.Context, provider peer.AddrInfo, contentCID string) ([]byte, error) {
	// Local verified content is cheapest. Otherwise prefer standard public
	// Bitswap, then fall back to PER's own authenticated block-exchange protocol.
	if local, localErr := x.store.GetPublicBlock(ctx, contentCID); localErr == nil {
		return local, nil
	} else if !errors.Is(localErr, datastore.ErrNotFound) {
		return nil, localErr
	}
	if x.publicBlockFetcher != nil {
		content, fetchErr := x.publicBlockFetcher.GetBlock(ctx, contentCID)
		if fetchErr == nil {
			actualCID, cidErr := ContentCID(content)
			if cidErr != nil || actualCID != contentCID {
				return nil, fmt.Errorf("%w: Bitswap returned an invalid block", ErrCorruptRecord)
			}
			return content, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	content, err := x.exchange.fetchFromPeer(ctx, provider, contentCID)
	if err == nil {
		return content, nil
	}
	// A provider may have an incomplete local replica. Keep every fetched byte
	// in memory until the complete entity DAG validates and installs atomically.
	return x.fetchBlock(ctx, contentCID)
}

func (x *EntitySync) fetchBlock(ctx context.Context, contentCID string) ([]byte, error) {
	decoded, err := decodeRawCID(contentCID)
	if err != nil {
		return nil, err
	}
	providerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	providers := x.routing.FindProvidersAsync(providerCtx, decoded, 0)
	var lastErr error
	for {
		select {
		case <-providerCtx.Done():
			if lastErr != nil && ctx.Err() == nil {
				return nil, lastErr
			}
			return nil, providerCtx.Err()
		case provider, ok := <-providers:
			if !ok {
				if lastErr != nil {
					return nil, lastErr
				}
				return nil, datastore.ErrNotFound
			}
			if provider.ID == "" || provider.ID == x.host.ID() {
				continue
			}
			content, fetchErr := x.exchange.fetchFromPeer(providerCtx, provider, contentCID)
			if fetchErr != nil {
				lastErr = fetchErr
				continue
			}
			return content, nil
		}
	}
}

func verifyCognitiveDAGBlocks(record *CognitiveRecord, commit entityCommit, blocks map[string][]byte) error {
	if !equalStringSlices(cognitiveCommitBlockCIDs(record), commit.CognitiveCIDs) {
		return ErrCorruptRecord
	}
	if record == nil {
		return nil
	}
	for index, belief := range record.Beliefs {
		payload, ok := blocks[record.BeliefCIDs[index]]
		if !ok {
			return fmt.Errorf("%w: missing cognitive belief block", ErrCorruptRecord)
		}
		expected, err := belief.CanonicalBytes()
		actualCID, cidErr := ContentCID(payload)
		if err != nil || cidErr != nil || actualCID != record.BeliefCIDs[index] || !bytes.Equal(payload, expected) {
			return fmt.Errorf("%w: invalid cognitive belief block", ErrCorruptRecord)
		}
	}
	for _, evidenceCID := range record.Inference.EvidenceCIDs {
		payload, ok := blocks[evidenceCID]
		if !ok {
			return fmt.Errorf("%w: missing cognitive evidence block", ErrCorruptRecord)
		}
		actualCID, err := ContentCID(payload)
		if err != nil || actualCID != evidenceCID {
			return fmt.Errorf("%w: invalid cognitive evidence block", ErrCorruptRecord)
		}
	}
	inferencePayload, ok := blocks[record.InferenceCID]
	if !ok {
		return fmt.Errorf("%w: missing cognitive inference block", ErrCorruptRecord)
	}
	expectedInference, err := json.Marshal(record.Inference)
	actualCID, cidErr := ContentCID(inferencePayload)
	if err != nil || cidErr != nil || actualCID != record.InferenceCID || !bytes.Equal(inferencePayload, expectedInference) {
		return fmt.Errorf("%w: invalid cognitive inference block", ErrCorruptRecord)
	}
	return nil
}

// InstallEntityDAG installs a verified entity DAG through the persistence boundary.
func (s *IPFSStore) InstallEntityDAG(ctx context.Context, manifest EntityManifest, blocks map[string][]byte) error {
	return s.installEntityDAG(ctx, manifest, blocks)
}

func (s *IPFSStore) installEntityDAG(ctx context.Context, manifest EntityManifest, blocks map[string][]byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if manifest.SchemaVersion != ipfsStoreSchema || manifest.RootCID == "" || manifest.Version == 0 {
		return ErrCorruptRecord
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	localHead, err := s.loadHead(ctx, manifest.RootCID)
	if err != nil {
		return err
	}
	localHeadFound := localHead == ""
	if localHead != "" {
		localCommits, err := s.loadCommits(ctx, manifest.RootCID)
		if err != nil {
			return err
		}
		if len(localCommits) == 0 {
			return ErrCorruptRecord
		}
		if localCommits[0].Version > manifest.Version {
			return ErrStaleVersion
		}
	}

	var expected uint64 = manifest.Version
	current := manifest.HeadCommitCID
	var chainRecords []Record
	var chainCommits []entityCommit
	outboxIndexes := make(map[string]string)
	for current != "" {
		payload, ok := blocks[current]
		if !ok {
			return fmt.Errorf("%w: missing commit block %s", ErrCorruptRecord, current)
		}
		actualCID, err := ContentCID(payload)
		if err != nil || actualCID != current {
			return fmt.Errorf("%w: commit CID mismatch", ErrCorruptRecord)
		}
		var commit entityCommit
		if err := json.Unmarshal(payload, &commit); err != nil {
			return ErrCorruptRecord
		}
		if commit.SchemaVersion != ipfsStoreSchema || commit.RootCID != manifest.RootCID || commit.Version != expected {
			return ErrCorruptRecord
		}
		// A newer remote head may extend local history, but it may not replace
		// an unrelated local branch for the same RootCID.
		if current == localHead {
			localHeadFound = true
		}
		recordBytes, recordOK := blocks[commit.ContentCID]
		messageBytes, messageOK := blocks[commit.OutboxCID]
		if !recordOK || !messageOK {
			return fmt.Errorf("%w: incomplete commit dependencies", ErrCorruptRecord)
		}
		for blockCID, content := range map[string][]byte{commit.ContentCID: recordBytes, commit.OutboxCID: messageBytes} {
			actual, err := ContentCID(content)
			if err != nil || actual != blockCID {
				return ErrCorruptRecord
			}
		}
		var record Record
		var message OutboxMessage
		if json.Unmarshal(recordBytes, &record) != nil || json.Unmarshal(messageBytes, &message) != nil {
			return ErrCorruptRecord
		}
		if err := verifyRecord(record); err != nil {
			return err
		}
		if err := verifyCognitiveDAGBlocks(record.Cognition, commit, blocks); err != nil {
			return err
		}
		if record.Identity.RootCID != manifest.RootCID || record.Snapshot.Version != expected ||
			record.Evidence.ToVersion != expected || record.Evidence.FromVersion != expected-1 {
			return ErrCorruptRecord
		}
		if err := validateOutboxEnvelope(record, message, manifest.RootCID, expected); err != nil {
			return err
		}
		if err := registerOutboxIndex(outboxIndexes, message.ID, commit.OutboxCID); err != nil {
			return err
		}
		if record.AOSDefinitionCID != commit.AOSDefinitionCID {
			return ErrCorruptRecord
		}
		if commit.AOSDefinitionCID != "" {
			definitionBytes, ok := blocks[commit.AOSDefinitionCID]
			if !ok {
				return fmt.Errorf("%w: missing AOS definition block", ErrCorruptRecord)
			}
			definition, decodeErr := DecodeAOSDefinitionBlock(definitionBytes)
			actualCID, cidErr := ContentCID(definitionBytes)
			if decodeErr != nil || cidErr != nil || actualCID != commit.AOSDefinitionCID || definition.RootCID != manifest.RootCID || definition.EffectiveEntityVersion > commit.Version {
				return ErrCorruptRecord
			}
			if record.AOSDefinition != nil {
				recordDefinitionCID, cidErr := record.AOSDefinition.BlockCID()
				if cidErr != nil || recordDefinitionCID != commit.AOSDefinitionCID {
					return ErrCorruptRecord
				}
			}
		} else if record.AOSDefinition != nil {
			return ErrCorruptRecord
		}
		chainRecords = append(chainRecords, record)
		chainCommits = append(chainCommits, commit)
		if expected == 1 {
			if commit.PreviousCommitCID != "" {
				return ErrCorruptRecord
			}
			current = ""
		} else {
			if commit.PreviousCommitCID == "" {
				return ErrCorruptRecord
			}
			current = commit.PreviousCommitCID
			expected--
		}
	}
	if len(chainRecords) != int(manifest.Version) || !localHeadFound {
		return ErrCorruptRecord
	}
	var previousDefinitionCID string
	for index := len(chainCommits) - 1; index >= 0; index-- {
		commit := chainCommits[index]
		if commit.AOSDefinitionCID != previousDefinitionCID {
			definitionBytes, ok := blocks[commit.AOSDefinitionCID]
			if !ok {
				return ErrCorruptRecord
			}
			definition, err := DecodeAOSDefinitionBlock(definitionBytes)
			if err != nil || definition.PreviousBlockCID != previousDefinitionCID || definition.EffectiveEntityVersion != commit.Version {
				return ErrCorruptRecord
			}
		}
		previousDefinitionCID = commit.AOSDefinitionCID
	}
	var previousEvidence string
	for index := len(chainRecords) - 1; index >= 0; index-- {
		record := chainRecords[index]
		if record.Snapshot.Version != uint64(len(chainRecords)-index) ||
			record.Evidence.PreviousHash != previousEvidence {
			return ErrCorruptRecord
		}
		previousEvidence = record.Evidence.Hash
	}
	if previousEvidence != manifest.EvidenceHash {
		return ErrCorruptRecord
	}
	batch, err := s.db.Batch(ctx)
	if err != nil {
		return err
	}
	for contentCID, content := range blocks {
		if err := batch.Put(ctx, blockKey(contentCID), content); err != nil {
			return err
		}
		if err := batch.Put(ctx, pinKey(contentCID), []byte(contentCID)); err != nil {
			return err
		}
	}
	if err := batch.Put(ctx, entityHeadKey(manifest.RootCID), []byte(manifest.HeadCommitCID)); err != nil {
		return err
	}
	for messageID, outboxCID := range outboxIndexes {
		if err := batch.Put(ctx, messageIDKey(messageID), []byte(outboxCID)); err != nil {
			return err
		}
	}
	rootsKey := datastore.NewKey("/per/entities/roots")
	rootsRaw, rootsReadErr := s.db.Get(ctx, rootsKey)
	rootsExists := rootsReadErr == nil
	if rootsReadErr != nil && !errors.Is(rootsReadErr, datastore.ErrNotFound) {
		return rootsReadErr
	}
	roots, err := s.loadRoots(ctx)
	if err != nil {
		return err
	}
	found := false
	rootsIndexChanged := false
	for _, root := range roots {
		if root == manifest.RootCID {
			found = true
			break
		}
	}
	if !found {
		rootsIndexChanged = true
		roots = append(roots, manifest.RootCID)
		encoded, err := json.Marshal(roots)
		if err != nil {
			return err
		}
		if err := batch.Put(ctx, datastore.NewKey("/per/entities/roots"), encoded); err != nil {
			return err
		}
	}
	checks := []cloudflareKVCondition{
		{Key: entityHeadKey(manifest.RootCID).String(), Exists: localHead != "", Value: []byte(localHead)},
	}
	if rootsIndexChanged {
		checks = append(checks, cloudflareKVCondition{Key: rootsKey.String(), Exists: rootsExists, Value: rootsRaw})
	}
	for messageID, outboxCID := range outboxIndexes {
		key := messageIDKey(messageID)
		current, readErr := s.db.Get(ctx, key)
		exists := readErr == nil
		if readErr != nil && !errors.Is(readErr, datastore.ErrNotFound) {
			return readErr
		}
		if exists && string(current) != outboxCID {
			return ErrOutboxMessageExists
		}
		checks = append(checks, cloudflareKVCondition{Key: key.String(), Exists: exists, Value: current})
	}
	if conditional, ok := batch.(interface {
		CommitIf(context.Context, []cloudflareKVCondition) error
	}); ok {
		return conditional.CommitIf(ctx, checks)
	}
	return batch.Commit(ctx)
}
