package per

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	cid "github.com/ipfs/go-cid"
)

// AOSDefinitionBlock is the immutable, version-bound representation of one
// declarative organism definition. Its block CID is distinct from DefinitionCID:
// DefinitionCID addresses the canonical manifest; the block CID also commits
// the predecessor block and the entity version at which the definition takes effect.
//
// The block is metadata, not an authorization credential. Its CID is bound to
// the authenticated Entity transition and carried by the commit/content DAG.
type AOSDefinitionBlock struct {
	SchemaVersion          uint8       `json:"schema_version"`
	RootCID                RootCID     `json:"root_cid"`
	DefinitionCID          string      `json:"definition_cid"`
	AssemblyCID            string      `json:"assembly_cid"`
	PreviousBlockCID       string      `json:"previous_block_cid,omitempty"`
	EffectiveEntityVersion uint64      `json:"effective_entity_version"`
	Manifest               AOSManifest `json:"manifest"`
}

type aosDefinitionBlockV1 struct {
	SchemaVersion          uint8       `json:"schema_version"`
	RootCID                RootCID     `json:"root_cid"`
	DefinitionCID          string      `json:"definition_cid"`
	PreviousBlockCID       string      `json:"previous_block_cid,omitempty"`
	EffectiveEntityVersion uint64      `json:"effective_entity_version"`
	Manifest               AOSManifest `json:"manifest"`
}

// NewAOSDefinitionBlock validates and snapshots a manifest for a specific
// entity version. previousBlockCID is empty only for the first definition and
// otherwise references the preceding version-bound AOS definition block.
func NewAOSDefinitionBlock(manifest AOSManifest, previousBlockCID string, effectiveEntityVersion uint64) (AOSDefinitionBlock, error) {
	definitionCID, err := manifest.DefinitionCID()
	if err != nil {
		return AOSDefinitionBlock{}, err
	}
	assembly, err := AssembleAOSManifest(manifest)
	if err != nil {
		return AOSDefinitionBlock{}, err
	}
	block := AOSDefinitionBlock{
		SchemaVersion:          AOSDefinitionBlockSchemaVersion,
		RootCID:                manifest.RootCID,
		DefinitionCID:          definitionCID,
		AssemblyCID:            assembly.AssemblyCID,
		PreviousBlockCID:       previousBlockCID,
		EffectiveEntityVersion: effectiveEntityVersion,
		Manifest:               cloneAOSManifest(manifest),
	}
	if err := block.Validate(); err != nil {
		return AOSDefinitionBlock{}, err
	}
	return block, nil
}

const AOSDefinitionBlockSchemaVersion uint8 = 2

// Validate checks identity, version linkage, predecessor encoding, and the
// manifest's content address. It does not assert that a transition was authorized.
func (block AOSDefinitionBlock) Validate() error {
	if (block.SchemaVersion != 1 && block.SchemaVersion != AOSDefinitionBlockSchemaVersion) ||
		block.RootCID == "" || block.EffectiveEntityVersion == 0 ||
		block.DefinitionCID == "" || block.Manifest.RootCID != block.RootCID {
		return fmt.Errorf("%w: invalid AOS definition block header", ErrCorruptRecord)
	}
	if block.PreviousBlockCID != "" {
		previous, err := cid.Decode(block.PreviousBlockCID)
		if err != nil || previous.Version() != 1 || previous.Type() != cid.Raw ||
			block.PreviousBlockCID == block.DefinitionCID {
			return fmt.Errorf("%w: invalid previous AOS definition CID", ErrCorruptRecord)
		}
	}
	actualDefinitionCID, err := block.Manifest.DefinitionCID()
	if err != nil || actualDefinitionCID != block.DefinitionCID {
		return fmt.Errorf("%w: AOS definition content address mismatch", ErrCorruptRecord)
	}
	assembly, err := AssembleAOSManifest(block.Manifest)
	if err != nil {
		return fmt.Errorf("%w: AOS assembly cannot be recomputed", ErrCorruptRecord)
	}
	if block.SchemaVersion == AOSDefinitionBlockSchemaVersion && assembly.AssemblyCID != block.AssemblyCID {
		return fmt.Errorf("%w: AOS assembly content address mismatch", ErrCorruptRecord)
	}
	if block.SchemaVersion == 1 && block.AssemblyCID != "" && block.AssemblyCID != assembly.AssemblyCID {
		return fmt.Errorf("%w: legacy AOS assembly content address mismatch", ErrCorruptRecord)
	}
	return nil
}

// CanonicalBytes returns the deterministic block payload after validation.
func (block AOSDefinitionBlock) CanonicalBytes() ([]byte, error) {
	if err := block.Validate(); err != nil {
		return nil, err
	}
	manifestBytes, err := block.Manifest.CanonicalBytes()
	if err != nil {
		return nil, err
	}
	var canonicalManifest AOSManifest
	if err := json.Unmarshal(manifestBytes, &canonicalManifest); err != nil {
		return nil, fmt.Errorf("per: decode canonical AOS manifest: %w", err)
	}
	canonical := block
	canonical.Manifest = canonicalManifest
	if block.SchemaVersion == 1 {
		legacy := aosDefinitionBlockV1{
			SchemaVersion: block.SchemaVersion,
			RootCID: block.RootCID,
			DefinitionCID: block.DefinitionCID,
			PreviousBlockCID: block.PreviousBlockCID,
			EffectiveEntityVersion: block.EffectiveEntityVersion,
			Manifest: canonicalManifest,
		}
		return json.Marshal(legacy)
	}
	return json.Marshal(canonical)
}

// BlockCID returns the CID of the complete version-bound definition block.
func (block AOSDefinitionBlock) BlockCID() (string, error) {
	payload, err := block.CanonicalBytes()
	if err != nil {
		return "", err
	}
	blockCID, err := ContentCID(payload)
	if err != nil {
		return "", err
	}
	if block.PreviousBlockCID != "" && block.PreviousBlockCID == blockCID {
		return "", fmt.Errorf("%w: cyclic AOS definition block", ErrCorruptRecord)
	}
	return blockCID, nil
}

// PutAOSDefinitionBlock stores and pins a validated immutable definition block.
// This primitive stores content only; entity-commit authorization and DAG linkage
// are enforced by the transition persistence integration, not by this method.
func (store *IPFSStore) PutAOSDefinitionBlock(ctx context.Context, block AOSDefinitionBlock) (string, error) {
	if store == nil || store.db == nil {
		return "", ErrInvalidConfig
	}
	payload, err := block.CanonicalBytes()
	if err != nil {
		return "", err
	}
	expectedCID, err := block.BlockCID()
	if err != nil {
		return "", err
	}
	actualCID, err := store.PutBlock(ctx, payload)
	if err != nil {
		return "", err
	}
	if actualCID != expectedCID {
		return "", fmt.Errorf("%w: stored AOS definition CID mismatch", ErrCorruptRecord)
	}
	return actualCID, nil
}

// GetAOSDefinitionBlock loads, CID-verifies, and canonically decodes a definition.
func (store *IPFSStore) GetAOSDefinitionBlock(ctx context.Context, blockCID string) (AOSDefinitionBlock, error) {
	if store == nil || store.db == nil {
		return AOSDefinitionBlock{}, ErrInvalidConfig
	}
	payload, err := store.GetBlock(ctx, blockCID)
	if err != nil {
		return AOSDefinitionBlock{}, err
	}
	block, err := DecodeAOSDefinitionBlock(payload)
	if err != nil {
		return AOSDefinitionBlock{}, err
	}
	actualCID, err := block.BlockCID()
	if err != nil || actualCID != blockCID {
		return AOSDefinitionBlock{}, fmt.Errorf("%w: AOS definition block CID mismatch", ErrCorruptRecord)
	}
	return block, nil
}

// DecodeAOSDefinitionBlock decodes and verifies an immutable definition payload.
func DecodeAOSDefinitionBlock(payload []byte) (AOSDefinitionBlock, error) {
	var block AOSDefinitionBlock
	if len(payload) == 0 || len(payload) > maxAOSManifestBytes+4096 {
		return block, fmt.Errorf("%w: invalid AOS definition block size", ErrCorruptRecord)
	}
	if err := json.Unmarshal(payload, &block); err != nil {
		return block, fmt.Errorf("%w: decode AOS definition block: %v", ErrCorruptRecord, err)
	}
	if block.SchemaVersion == 1 {
		assembly, err := AssembleAOSManifest(block.Manifest)
		if err != nil {
			return block, fmt.Errorf("%w: recompute legacy AOS assembly: %v", ErrCorruptRecord, err)
		}
		block.AssemblyCID = assembly.AssemblyCID
	}
	canonical, err := block.CanonicalBytes()
	if err != nil {
		return block, err
	}
	if !bytes.Equal(canonical, payload) {
		return block, fmt.Errorf("%w: non-canonical AOS definition block", ErrCorruptRecord)
	}
	return block, nil
}
