package per

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/cockroachdb/pebble/v2"
	cid "github.com/ipfs/go-cid"
	datastore "github.com/ipfs/go-datastore"
	pebbleds "github.com/ipfs/go-ds-pebble"
	mh "github.com/multiformats/go-multihash"
)

const ipfsStoreSchema = 1

// IPFSStore persists immutable CIDv1 blocks and content-addressed entity commits.
// It follows PrismaTec-Core's CIDv1/raw/SHA-256 block format and AlsetOS's
// persistent IPFS datastore substrate. Pebble is the local datastore backend;
// no SQL schema or relational persistence is involved. One process owns a store
// path; other nodes keep independent stores and exchange content through peers.
type IPFSStore struct {
	db datastore.Batching
	mu sync.Mutex
}

type entityCommit struct {
	SchemaVersion     int       `json:"schema_version"`
	RootCID           RootCID   `json:"root_cid"`
	Version           uint64    `json:"version"`
	PreviousCommitCID string    `json:"previous_commit_cid,omitempty"`
	ContentCID        string    `json:"content_cid"`
	OutboxCID         string    `json:"outbox_cid"`
	CognitiveCIDs     []string  `json:"cognitive_cids,omitempty"`
	AOSDefinitionCID  string    `json:"aos_definition_cid,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
}

type outboxState struct {
	Attempts      uint32    `json:"attempts,omitempty"`
	LastError     string    `json:"last_error,omitempty"`
	NextAttemptAt time.Time `json:"next_attempt_at,omitempty"`
	LeaseOwner    string    `json:"lease_owner,omitempty"`
	LeaseUntil    time.Time `json:"lease_until,omitempty"`
	AckedAt       time.Time `json:"acked_at,omitempty"`
}

// OpenIPFSStore opens the durable CID block datastore. pebble.Sync ensures
// successful writes are flushed through the WAL before the operation returns.
func OpenIPFSStore(path string) (*IPFSStore, error) {
	if path == "" {
		return nil, ErrInvalidConfig
	}
	db, err := pebbleds.NewDatastore(path, pebbleds.WithPebbleWriteOptions(pebble.Sync))
	if err != nil {
		return nil, fmt.Errorf("per: open IPFS datastore: %w", err)
	}
	return openIPFSStoreWithDatastore(context.Background(), db)
}

// OpenIPFSStoreWithDatastore attaches PER's persistence engine to a caller-supplied
// transactional datastore. The returned store owns and closes the datastore.
func OpenIPFSStoreWithDatastore(ctx context.Context, db datastore.Batching) (*IPFSStore, error) {
	return openIPFSStoreWithDatastore(ctx, db)
}

// openIPFSStoreWithDatastore attaches PER's complete persistence engine to a
// transactional datastore. All semantic validation remains in this package.
func openIPFSStoreWithDatastore(ctx context.Context, db datastore.Batching) (*IPFSStore, error) {
	if db == nil {
		return nil, ErrInvalidConfig
	}
	store := &IPFSStore{db: db}
	if err := store.initialize(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

// Close releases the datastore. Only one process may own a Pebble path at a time.
func (s *IPFSStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// ContentCID computes the IPFS CIDv1 raw/SHA-256 form used by PrismaTec-Core.
func ContentCID(content []byte) (string, error) {
	hash, err := mh.Sum(content, mh.SHA2_256, -1)
	if err != nil {
		return "", fmt.Errorf("per: calculate content multihash: %w", err)
	}
	return cid.NewCidV1(cid.Raw, hash).String(), nil
}

func (s *IPFSStore) initialize(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := datastore.NewKey("/per/schema")
	current, err := s.db.Get(ctx, key)
	if err == nil {
		if string(current) != fmt.Sprint(ipfsStoreSchema) {
			return fmt.Errorf("per: unsupported IPFS store schema %q", current)
		}
		return nil
	}
	if !errors.Is(err, datastore.ErrNotFound) {
		return err
	}
	return s.db.Put(ctx, key, []byte(fmt.Sprint(ipfsStoreSchema)))
}

func rootKey(root RootCID) string {
	sum := sha256.Sum256([]byte(root))
	return hex.EncodeToString(sum[:])
}

func equalStringSlices(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func idKey(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

func entityHeadKey(root RootCID) datastore.Key {
	return datastore.NewKey("/per/entities/" + rootKey(root) + "/head")
}
func messageStateKey(id string) datastore.Key {
	return datastore.NewKey("/per/outbox/state/" + idKey(id))
}
func messageIDKey(id string) datastore.Key {
	return datastore.NewKey("/per/outbox/id/" + idKey(id))
}
func blockKey(contentCID string) datastore.Key {
	return datastore.NewKey("/ipfs/blocks/" + contentCID)
}
func pinKey(contentCID string) datastore.Key {
	return datastore.NewKey("/ipfs/pins/" + contentCID)
}
func privateBlockKey(contentCID string) datastore.Key {
	return datastore.NewKey("/ipfs/private/" + contentCID)
}

func (s *IPFSStore) putBlock(ctx context.Context, batch datastore.Batch, content []byte) (string, error) {
	contentCID, err := ContentCID(content)
	if err != nil {
		return "", err
	}
	if err := batch.Put(ctx, blockKey(contentCID), content); err != nil {
		return "", fmt.Errorf("per: stage IPFS block %s: %w", contentCID, err)
	}
	if err := batch.Put(ctx, pinKey(contentCID), []byte(contentCID)); err != nil {
		return "", fmt.Errorf("per: stage IPFS pin %s: %w", contentCID, err)
	}
	return contentCID, nil
}

func (s *IPFSStore) getBlock(ctx context.Context, contentCID string) ([]byte, error) {
	decoded, err := cid.Decode(contentCID)
	if err != nil || decoded.Version() != 1 || decoded.Type() != cid.Raw {
		return nil, fmt.Errorf("%w: invalid raw CIDv1 %q", ErrCorruptRecord, contentCID)
	}
	content, err := s.db.Get(ctx, blockKey(contentCID))
	if err != nil {
		return nil, fmt.Errorf("per: read IPFS block %s: %w", contentCID, err)
	}
	actual, err := ContentCID(content)
	if err != nil || actual != contentCID {
		return nil, fmt.Errorf("%w: block %s failed CID verification", ErrCorruptRecord, contentCID)
	}
	return content, nil
}

// PutBlock stores and pins arbitrary immutable content, returning its CIDv1.
func (s *IPFSStore) PutBlock(ctx context.Context, content []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	batch, err := s.db.Batch(ctx)
	if err != nil {
		return "", err
	}
	contentCID, err := s.putBlock(ctx, batch, content)
	if err != nil {
		return "", err
	}
	if err := batch.Commit(ctx); err != nil {
		return "", fmt.Errorf("per: commit IPFS block: %w", err)
	}
	return contentCID, nil
}

// PutPrivateBlock stores ciphertext and its RootCID/namespace scope atomically.
// The public block-exchange handler must refuse blocks carrying this marker.
func (s *IPFSStore) PutPrivateBlock(ctx context.Context, root RootCID, namespace string, ciphertext []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if s == nil || s.db == nil || root == "" || namespace == "" || len(ciphertext) == 0 || len(ciphertext) > maxExchangeBlockSize {
		return "", ErrInvalidConfig
	}
	metadata, err := json.Marshal(PrivateBlockMetadata{RootCID: root, Namespace: namespace})
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	batch, err := s.db.Batch(ctx)
	if err != nil {
		return "", err
	}
	contentCID, err := s.putBlock(ctx, batch, ciphertext)
	if err != nil {
		return "", err
	}
	metadataKey := privateBlockKey(contentCID)
	previousMetadata, metadataErr := s.db.Get(ctx, metadataKey)
	metadataExists := metadataErr == nil
	if metadataErr != nil && !errors.Is(metadataErr, datastore.ErrNotFound) {
		return "", metadataErr
	}
	if metadataExists && string(previousMetadata) != string(metadata) {
		return "", ErrPrivateContentAccessDenied
	}
	if err := batch.Put(ctx, metadataKey, metadata); err != nil {
		return "", fmt.Errorf("per: stage private block metadata: %w", err)
	}
	var commitErr error
	if conditional, ok := batch.(interface {
		CommitIf(context.Context, []cloudflareKVCondition) error
	}); ok {
		commitErr = conditional.CommitIf(ctx, []cloudflareKVCondition{{Key: metadataKey.String(), Exists: metadataExists, Value: previousMetadata}})
	} else {
		commitErr = batch.Commit(ctx)
	}
	if commitErr != nil {
		return "", fmt.Errorf("per: commit private block: %w", commitErr)
	}
	return contentCID, nil
}

// PrivateBlockMetadata returns the immutable scope recorded with a private CID.
func (s *IPFSStore) PrivateBlockMetadata(ctx context.Context, contentCID string) (PrivateBlockMetadata, error) {
	if s == nil || s.db == nil {
		return PrivateBlockMetadata{}, ErrInvalidConfig
	}
	if err := ctx.Err(); err != nil {
		return PrivateBlockMetadata{}, err
	}
	if _, err := s.getBlock(ctx, contentCID); err != nil {
		return PrivateBlockMetadata{}, err
	}
	data, err := s.db.Get(ctx, privateBlockKey(contentCID))
	if err != nil {
		return PrivateBlockMetadata{}, err
	}
	var metadata PrivateBlockMetadata
	if err := json.Unmarshal(data, &metadata); err != nil || metadata.RootCID == "" || metadata.Namespace == "" {
		return PrivateBlockMetadata{}, fmt.Errorf("%w: invalid private block metadata", ErrCorruptRecord)
	}
	return metadata, nil
}

// IsPrivateBlock reports whether a CID is marked private in this store.
func (s *IPFSStore) IsPrivateBlock(ctx context.Context, contentCID string) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrInvalidConfig
	}
	_, err := s.PrivateBlockMetadata(ctx, contentCID)
	if errors.Is(err, datastore.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// GetPublicBlock atomically checks the privacy marker and reads a public block.
// PutPrivateBlock uses the same store lock, so a CID cannot become private between
// the check and the read performed by a public exchange handler.
func (s *IPFSStore) GetPublicBlock(ctx context.Context, contentCID string) ([]byte, error) {
	if s == nil || s.db == nil {
		return nil, ErrInvalidConfig
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if guarded, ok := s.db.(interface {
		GetPublicBlock(context.Context, string) ([]byte, error)
	}); ok {
		return guarded.GetPublicBlock(ctx, contentCID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	private, err := s.IsPrivateBlock(ctx, contentCID)
	if err != nil {
		return nil, err
	}
	if private {
		return nil, ErrPrivateBlockRequired
	}
	return s.getBlock(ctx, contentCID)
}

// GetBlock reads and verifies the content against its CID before returning it.
func (s *IPFSStore) GetBlock(ctx context.Context, contentCID string) ([]byte, error) {
	return s.getBlock(ctx, contentCID)
}

// HasBlock reports whether a valid content block exists.
func (s *IPFSStore) HasBlock(ctx context.Context, contentCID string) (bool, error) {
	_, err := s.getBlock(ctx, contentCID)
	if errors.Is(err, datastore.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// Pin marks an existing block as retained in the local IPFS store.
func (s *IPFSStore) Pin(ctx context.Context, contentCID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := s.getBlock(ctx, contentCID); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.Put(ctx, pinKey(contentCID), []byte(contentCID))
}

func (s *IPFSStore) loadHead(ctx context.Context, root RootCID) (string, error) {
	head, err := s.db.Get(ctx, entityHeadKey(root))
	if errors.Is(err, datastore.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return string(head), nil
}

func (s *IPFSStore) loadCommits(ctx context.Context, root RootCID) ([]entityCommit, error) {
	head, err := s.loadHead(ctx, root)
	if err != nil || head == "" {
		return nil, err
	}
	var commits []entityCommit
	seen := make(map[string]struct{})
	var expected uint64
	for current := head; current != ""; {
		if _, ok := seen[current]; ok {
			return nil, fmt.Errorf("%w: commit cycle at %s", ErrCorruptRecord, current)
		}
		seen[current] = struct{}{}
		payload, err := s.getBlock(ctx, current)
		if err != nil {
			return nil, err
		}
		var commit entityCommit
		if err := json.Unmarshal(payload, &commit); err != nil {
			return nil, fmt.Errorf("%w: decode entity commit: %v", ErrCorruptRecord, err)
		}
		if commit.SchemaVersion != ipfsStoreSchema || commit.RootCID != root ||
			commit.Version == 0 || commit.ContentCID == "" || commit.OutboxCID == "" {
			return nil, ErrCorruptRecord
		}
		if expected != 0 && commit.Version != expected-1 {
			return nil, fmt.Errorf("%w: commit version gap", ErrCorruptRecord)
		}
		commits = append(commits, commit)
		expected = commit.Version
		current = commit.PreviousCommitCID
	}
	if len(commits) > 0 && commits[len(commits)-1].Version != 1 {
		return nil, fmt.Errorf("%w: incomplete commit chain", ErrCorruptRecord)
	}
	return commits, nil
}

func reverseCommits(commits []entityCommit) {
	for left, right := 0, len(commits)-1; left < right; left, right = left+1, right-1 {
		commits[left], commits[right] = commits[right], commits[left]
	}
}

func (s *IPFSStore) loadRecordAndMessage(ctx context.Context, commit entityCommit) (Record, OutboxMessage, error) {
	recordBytes, err := s.getBlock(ctx, commit.ContentCID)
	if err != nil {
		return Record{}, OutboxMessage{}, err
	}
	var record Record
	if err := json.Unmarshal(recordBytes, &record); err != nil {
		return Record{}, OutboxMessage{}, fmt.Errorf("%w: decode record block: %v", ErrCorruptRecord, err)
	}
	messageBytes, err := s.getBlock(ctx, commit.OutboxCID)
	if err != nil {
		return Record{}, OutboxMessage{}, err
	}
	var message OutboxMessage
	if err := json.Unmarshal(messageBytes, &message); err != nil {
		return Record{}, OutboxMessage{}, fmt.Errorf("%w: decode outbox block: %v", ErrCorruptRecord, err)
	}
	if err := verifyRecord(record); err != nil {
		return Record{}, OutboxMessage{}, err
	}
	if record.Cognition != nil {
		if err := s.VerifyCoreBeliefsEvidence(ctx, record.Cognition.Beliefs); err != nil {
			return Record{}, OutboxMessage{}, err
		}
		if err := s.VerifyCognitiveRecordBlocks(ctx, *record.Cognition); err != nil {
			return Record{}, OutboxMessage{}, err
		}
	}
	if commit.AOSDefinitionCID != "" {
		definition, err := s.GetAOSDefinitionBlock(ctx, commit.AOSDefinitionCID)
		if err != nil || definition.RootCID != commit.RootCID || definition.EffectiveEntityVersion > commit.Version {
			return Record{}, OutboxMessage{}, ErrCorruptRecord
		}
	}
	if record.Identity.RootCID != commit.RootCID || record.Snapshot.Version != commit.Version ||
		!equalStringSlices(cognitiveCommitBlockCIDs(record.Cognition), commit.CognitiveCIDs) ||
		record.AOSDefinitionCID != commit.AOSDefinitionCID {
		return Record{}, OutboxMessage{}, ErrCorruptRecord
	}
	// Every read path (recovery, history, and outbox claims) must enforce the
	// same envelope-to-record integrity rule as remote DAG installation.
	if err := validateOutboxEnvelope(record, message, commit.RootCID, commit.Version); err != nil {
		return Record{}, OutboxMessage{}, err
	}
	return record, message, nil
}

// LoadRecords reconstructs the immutable history by following commit CIDs.
func (s *IPFSStore) LoadRecords(ctx context.Context, root RootCID) ([]Record, error) {
	commits, err := s.loadCommits(ctx, root)
	if err != nil {
		return nil, err
	}
	reverseCommits(commits)
	records := make([]Record, 0, len(commits))
	var previousDefinitionCID string
	for _, commit := range commits {
		record, _, err := s.loadRecordAndMessage(ctx, commit)
		if err != nil {
			return nil, err
		}
		if commit.AOSDefinitionCID != previousDefinitionCID {
			definition, err := s.GetAOSDefinitionBlock(ctx, commit.AOSDefinitionCID)
			if err != nil || definition.PreviousBlockCID != previousDefinitionCID ||
				definition.EffectiveEntityVersion != commit.Version {
				return nil, ErrCorruptRecord
			}
		}
		previousDefinitionCID = commit.AOSDefinitionCID
		records = append(records, record)
	}
	return records, nil
}

func (s *IPFSStore) loadRoots(ctx context.Context) ([]RootCID, error) {
	data, err := s.db.Get(ctx, datastore.NewKey("/per/entities/roots"))
	if errors.Is(err, datastore.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var roots []RootCID
	if err := json.Unmarshal(data, &roots); err != nil {
		return nil, fmt.Errorf("%w: decode RootCID index: %v", ErrCorruptRecord, err)
	}
	sort.Slice(roots, func(i, j int) bool { return roots[i] < roots[j] })
	return roots, nil
}

func (s *IPFSStore) loadOutboxState(ctx context.Context, id string) (outboxState, error) {
	stateCID, err := s.db.Get(ctx, messageStateKey(id))
	if errors.Is(err, datastore.ErrNotFound) {
		return outboxState{}, nil
	}
	if err != nil {
		return outboxState{}, err
	}
	data, err := s.getBlock(ctx, string(stateCID))
	if err != nil {
		return outboxState{}, err
	}
	var state outboxState
	if err := json.Unmarshal(data, &state); err != nil {
		return outboxState{}, fmt.Errorf("%w: decode outbox state: %v", ErrCorruptRecord, err)
	}
	return state, nil
}

func (s *IPFSStore) stageOutboxState(ctx context.Context, batch datastore.Batch, id string, state outboxState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	stateCID, err := s.putBlock(ctx, batch, data)
	if err != nil {
		return err
	}
	return batch.Put(ctx, messageStateKey(id), []byte(stateCID))
}

// PersistWithOutbox stores record, outbox envelope and commit manifest as immutable
// CID blocks, then moves the entity head in one atomic datastore commit. The head
// pointer is the commit point; unreferenced blocks from a failed batch are not visible.
func (s *IPFSStore) PersistWithOutbox(ctx context.Context, record Record, message OutboxMessage) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := verifyRecord(record); err != nil {
		return err
	}
	if record.Cognition != nil {
		if err := s.VerifyCoreBeliefsEvidence(ctx, record.Cognition.Beliefs); err != nil {
			return err
		}
	}
	if message.ID == "" || message.TransitionID == "" ||
		message.ID != outboxMessageID(record.Identity.RootCID, message.TransitionID) ||
		message.RootCID != record.Identity.RootCID ||
		message.Sequence != record.Snapshot.Version ||
		message.TransitionID != record.Evidence.TransitionID ||
		message.Record.Identity.RootCID != record.Identity.RootCID ||
		message.Record.Snapshot.Version != record.Snapshot.Version ||
		message.Record.Evidence.Hash != record.Evidence.Hash {
		return ErrCorruptRecord
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	head, err := s.loadHead(ctx, record.Identity.RootCID)
	if err != nil {
		return err
	}
	var previousVersion uint64
	var previousAOSDefinitionCID string
	if head != "" {
		// Read only the current head commit. Walking the complete history on every
		// append would make N sequential commits require O(N²) chain reads.
		headBytes, err := s.getBlock(ctx, head)
		if err != nil {
			return err
		}
		var headCommit entityCommit
		if err := json.Unmarshal(headBytes, &headCommit); err != nil {
			return fmt.Errorf("%w: decode current head commit: %v", ErrCorruptRecord, err)
		}
		if headCommit.SchemaVersion != ipfsStoreSchema || headCommit.RootCID != record.Identity.RootCID ||
			headCommit.Version == 0 || headCommit.ContentCID == "" || headCommit.OutboxCID == "" {
			return ErrCorruptRecord
		}
		if headCommit.Version == ^uint64(0) {
			return ErrVersionExhausted
		}
		previousVersion = headCommit.Version
		previousAOSDefinitionCID = headCommit.AOSDefinitionCID
		previousRecordBytes, err := s.getBlock(ctx, headCommit.ContentCID)
		if err != nil {
			return err
		}
		var previousRecord Record
		if err := json.Unmarshal(previousRecordBytes, &previousRecord); err != nil {
			return fmt.Errorf("%w: decode previous head record: %v", ErrCorruptRecord, err)
		}
		if err := verifyRecord(previousRecord); err != nil {
			return err
		}
		if previousRecord.Identity.RootCID != record.Identity.RootCID ||
			previousRecord.Snapshot.Version != previousVersion ||
			previousRecord.AOSDefinitionCID != headCommit.AOSDefinitionCID ||
			record.Evidence.PreviousHash != previousRecord.Evidence.Hash {
			return ErrCorruptRecord
		}
	} else if record.Evidence.PreviousHash != "" {
		return ErrCorruptRecord
	}
	if record.Snapshot.Version != previousVersion+1 ||
		record.Evidence.FromVersion != previousVersion ||
		record.Evidence.ToVersion != record.Snapshot.Version {
		return ErrStaleVersion
	}
	if record.AOSDefinition != nil {
		definition := record.AOSDefinition
		definitionCID, err := definition.BlockCID()
		if err != nil || definition.RootCID != record.Identity.RootCID ||
			definition.EffectiveEntityVersion != record.Snapshot.Version ||
			definition.PreviousBlockCID != previousAOSDefinitionCID ||
			record.AOSDefinitionCID != definitionCID {
			return ErrCorruptRecord
		}
	} else if record.AOSDefinitionCID != previousAOSDefinitionCID {
		return ErrCorruptRecord
	}
	if _, err := s.db.Get(ctx, messageIDKey(message.ID)); err == nil {
		return ErrOutboxMessageExists
	} else if !errors.Is(err, datastore.ErrNotFound) {
		return err
	}

	message.Record = record
	recordBytes, err := json.Marshal(record)
	if err != nil {
		return err
	}
	messageBytes, err := json.Marshal(message)
	if err != nil {
		return err
	}
	batch, err := s.db.Batch(ctx)
	if err != nil {
		return err
	}
	if record.Cognition != nil {
		for index, belief := range record.Cognition.Beliefs {
			payload, err := belief.CanonicalBytes()
			if err != nil {
				return err
			}
			contentCID, err := s.putBlock(ctx, batch, payload)
			if err != nil {
				return err
			}
			if contentCID != record.Cognition.BeliefCIDs[index] {
				return ErrCorruptRecord
			}
		}
		inferenceBytes, err := json.Marshal(record.Cognition.Inference)
		if err != nil {
			return err
		}
		inferenceCID, err := s.putBlock(ctx, batch, inferenceBytes)
		if err != nil {
			return err
		}
		if inferenceCID != record.Cognition.InferenceCID {
			return ErrCorruptRecord
		}
	}
	recordCID, err := s.putBlock(ctx, batch, recordBytes)
	if err != nil {
		return err
	}
	messageCID, err := s.putBlock(ctx, batch, messageBytes)
	if err != nil {
		return err
	}
	if record.AOSDefinition != nil {
		definitionBytes, err := record.AOSDefinition.CanonicalBytes()
		if err != nil {
			return err
		}
		definitionCID, err := s.putBlock(ctx, batch, definitionBytes)
		if err != nil || definitionCID != record.AOSDefinitionCID {
			return ErrCorruptRecord
		}
	}
	commit := entityCommit{
		SchemaVersion:     ipfsStoreSchema,
		RootCID:           record.Identity.RootCID,
		Version:           record.Snapshot.Version,
		PreviousCommitCID: head,
		ContentCID:        recordCID,
		OutboxCID:         messageCID,
		CognitiveCIDs:     cognitiveCommitBlockCIDs(record.Cognition),
		AOSDefinitionCID:  record.AOSDefinitionCID,
		CreatedAt:         time.Now().UTC(),
	}
	commitBytes, err := json.Marshal(commit)
	if err != nil {
		return err
	}
	commitCID, err := s.putBlock(ctx, batch, commitBytes)
	if err != nil {
		return err
	}
	if err := batch.Put(ctx, entityHeadKey(record.Identity.RootCID), []byte(commitCID)); err != nil {
		return err
	}
	if err := batch.Put(ctx, messageIDKey(message.ID), []byte(messageCID)); err != nil {
		return err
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
		if root == record.Identity.RootCID {
			found = true
			break
		}
	}
	if !found {
		rootsIndexChanged = true
		roots = append(roots, record.Identity.RootCID)
		sort.Slice(roots, func(i, j int) bool { return roots[i] < roots[j] })
		encodedRoots, err := json.Marshal(roots)
		if err != nil {
			return err
		}
		if err := batch.Put(ctx, datastore.NewKey("/per/entities/roots"), encodedRoots); err != nil {
			return err
		}
	}
	checks := []cloudflareKVCondition{
		{Key: entityHeadKey(record.Identity.RootCID).String(), Exists: head != "", Value: []byte(head)},
		{Key: messageIDKey(message.ID).String(), Exists: false},
	}
	if rootsIndexChanged {
		checks = append(checks, cloudflareKVCondition{Key: rootsKey.String(), Exists: rootsExists, Value: rootsRaw})
	}
	var commitErr error
	if conditional, ok := batch.(interface {
		CommitIf(context.Context, []cloudflareKVCondition) error
	}); ok {
		commitErr = conditional.CommitIf(ctx, checks)
	} else {
		commitErr = batch.Commit(ctx)
	}
	if commitErr != nil {
		return fmt.Errorf("per: commit IPFS entity head: %w", commitErr)
	}
	return nil
}

// Claim persists a lease before returning its message. It preserves FIFO per RootCID;
// independent entities can advance concurrently within one dispatcher batch.
func (s *IPFSStore) Claim(ctx context.Context, worker string, limit int, lease time.Duration) ([]OutboxMessage, error) {
	if worker == "" || limit <= 0 || lease <= 0 {
		return nil, ErrInvalidOutboxClaim
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	roots, err := s.loadRoots(ctx)
	if err != nil {
		return nil, err
	}
	start := 0
	if cursor, cursorErr := s.db.Get(ctx, datastore.NewKey("/per/outbox/claim-cursor")); cursorErr == nil {
		for index, root := range roots {
			if string(root) > string(cursor) {
				start = index
				break
			}
			if index == len(roots)-1 {
				start = 0
			}
		}
	} else if !errors.Is(cursorErr, datastore.ErrNotFound) {
		return nil, cursorErr
	}
	orderedRoots := make([]RootCID, 0, len(roots))
	if len(roots) > 0 {
		orderedRoots = append(orderedRoots, roots[start:]...)
		orderedRoots = append(orderedRoots, roots[:start]...)
	}
	var batch datastore.Batch
	var leaseChecks []cloudflareKVCondition
	now := time.Now().UTC()
	claimed := make([]OutboxMessage, 0, limit)
	var lastClaimedRoot RootCID
	for _, root := range orderedRoots {
		if len(claimed) >= limit {
			break
		}
		commits, err := s.loadCommits(ctx, root)
		if err != nil {
			return nil, err
		}
		reverseCommits(commits)
		for _, commit := range commits {
			_, message, err := s.loadRecordAndMessage(ctx, commit)
			if err != nil {
				return nil, err
			}
			stateKey := messageStateKey(message.ID)
			previousStateCID, stateReadErr := s.db.Get(ctx, stateKey)
			stateExists := stateReadErr == nil
			if stateReadErr != nil && !errors.Is(stateReadErr, datastore.ErrNotFound) {
				return nil, stateReadErr
			}
			state, err := s.loadOutboxState(ctx, message.ID)
			if err != nil {
				return nil, err
			}
			if !state.AckedAt.IsZero() {
				continue
			}
			if (!state.LeaseUntil.IsZero() && now.Before(state.LeaseUntil)) ||
				(!state.NextAttemptAt.IsZero() && now.Before(state.NextAttemptAt)) {
				break
			}
			state.LeaseOwner, state.LeaseUntil = worker, now.Add(lease)
			leaseChecks = append(leaseChecks, cloudflareKVCondition{Key: stateKey.String(), Exists: stateExists, Value: previousStateCID})
			if batch == nil {
				batch, err = s.db.Batch(ctx)
				if err != nil {
					return nil, err
				}
			}
			if err := s.stageOutboxState(ctx, batch, message.ID, state); err != nil {
				return nil, err
			}
			message.Attempts, message.LastError = state.Attempts, state.LastError
			claimed = append(claimed, message)
			lastClaimedRoot = root
			break
		}
	}
	if len(claimed) == 0 {
		return nil, nil
	}
	if err := batch.Put(ctx, datastore.NewKey("/per/outbox/claim-cursor"), []byte(lastClaimedRoot)); err != nil {
		return nil, err
	}
	var commitErr error
	if conditional, ok := batch.(interface {
		CommitIf(context.Context, []cloudflareKVCondition) error
	}); ok {
		commitErr = conditional.CommitIf(ctx, leaseChecks)
	} else {
		commitErr = batch.Commit(ctx)
	}
	if commitErr != nil {
		return nil, fmt.Errorf("per: persist IPFS outbox leases: %w", commitErr)
	}
	return claimed, nil
}

func (s *IPFSStore) Ack(ctx context.Context, id, worker string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	stateKey := messageStateKey(id)
	previousStateCID, stateReadErr := s.db.Get(ctx, stateKey)
	stateExists := stateReadErr == nil
	if stateReadErr != nil && !errors.Is(stateReadErr, datastore.ErrNotFound) {
		return stateReadErr
	}
	state, err := s.loadOutboxState(ctx, id)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if !state.AckedAt.IsZero() || state.LeaseOwner != worker ||
		state.LeaseUntil.IsZero() || !now.Before(state.LeaseUntil) {
		return ErrOutboxLeaseLost
	}
	state.AckedAt = now
	state.LeaseOwner, state.LeaseUntil = "", time.Time{}
	batch, err := s.db.Batch(ctx)
	if err != nil {
		return err
	}
	if err := s.stageOutboxState(ctx, batch, id, state); err != nil {
		return err
	}
	if conditional, ok := batch.(interface {
		CommitIf(context.Context, []cloudflareKVCondition) error
	}); ok {
		return conditional.CommitIf(ctx, []cloudflareKVCondition{{Key: stateKey.String(), Exists: stateExists, Value: previousStateCID}})
	}
	return batch.Commit(ctx)
}

func (s *IPFSStore) Retry(ctx context.Context, id, worker string, next time.Time, message string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	stateKey := messageStateKey(id)
	previousStateCID, stateReadErr := s.db.Get(ctx, stateKey)
	stateExists := stateReadErr == nil
	if stateReadErr != nil && !errors.Is(stateReadErr, datastore.ErrNotFound) {
		return stateReadErr
	}
	state, err := s.loadOutboxState(ctx, id)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if !state.AckedAt.IsZero() || state.LeaseOwner != worker ||
		state.LeaseUntil.IsZero() || !now.Before(state.LeaseUntil) {
		return ErrOutboxLeaseLost
	}
	if state.Attempts < ^uint32(0) {
		state.Attempts++
	}
	state.LastError = message
	state.NextAttemptAt = next.UTC()
	state.LeaseOwner, state.LeaseUntil = "", time.Time{}
	batch, err := s.db.Batch(ctx)
	if err != nil {
		return err
	}
	if err := s.stageOutboxState(ctx, batch, id, state); err != nil {
		return err
	}
	if conditional, ok := batch.(interface {
		CommitIf(context.Context, []cloudflareKVCondition) error
	}); ok {
		return conditional.CommitIf(ctx, []cloudflareKVCondition{{Key: stateKey.String(), Exists: stateExists, Value: previousStateCID}})
	}
	return batch.Commit(ctx)
}

// PendingCount reports all messages not yet acknowledged across known RootCIDs.
func (s *IPFSStore) PendingCount(ctx context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	roots, err := s.loadRoots(ctx)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, root := range roots {
		commits, err := s.loadCommits(ctx, root)
		if err != nil {
			return 0, err
		}
		for _, commit := range commits {
			_, message, err := s.loadRecordAndMessage(ctx, commit)
			if err != nil {
				return 0, err
			}
			state, err := s.loadOutboxState(ctx, message.ID)
			if err != nil {
				return 0, err
			}
			if state.AckedAt.IsZero() {
				count++
			}
		}
	}
	return count, nil
}

var _ Persister = (*IPFSStore)(nil)
var _ AtomicOutboxPersister = (*IPFSStore)(nil)
var _ OutboxStore = (*IPFSStore)(nil)
var _ RecordLoader = (*IPFSStore)(nil)
