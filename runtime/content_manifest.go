package per

import (
	"bytes"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"context"
	"mime"
	"path"
	"sort"
	"strings"
)

type ContentManifestCID string

// ContentCID identifies an immutable content block; it is not a manifest identity.
type ContentCID string

const ContentManifestSchemaVersion uint32 = 1

const (
	cidVersion1 = uint64(1)
	cidCodecRaw = uint64(0x55)
	multihashSHA2_256 = uint64(0x12)
)

var ErrInvalidContentManifest = errors.New("per: invalid content manifest")

// ContentEntry identifies immutable bytes stored independently by their CID.
// Path is a logical name inside the entity manifest, not a filesystem path.
type ContentEntry struct {
	Path string `json:"path"`
	MediaType string `json:"media_type"`
	CID ContentCID `json:"cid"`
	Size uint64 `json:"size"`
}

// ContentManifest binds a set of immutable content blocks to one entity version.
// RootCID remains stable while EntityVersion and this manifest CID evolve.
type ContentManifest struct {
	SchemaVersion uint32 `json:"schema_version"`
	RootCID RootCID `json:"root_cid"`
	EntityVersion uint64 `json:"entity_version"`
	Entries []ContentEntry `json:"entries"`
}

func NewContentManifest(root RootCID, version uint64, entries []ContentEntry) (ContentManifest, error) {
	manifest := ContentManifest{
		SchemaVersion: ContentManifestSchemaVersion,
		RootCID: root,
		EntityVersion: version,
		Entries: append(make([]ContentEntry, 0, len(entries)), entries...),
	}
	if err := manifest.Validate(); err != nil { return ContentManifest{}, err }
	sort.Slice(manifest.Entries, func(i, j int) bool { return manifest.Entries[i].Path < manifest.Entries[j].Path })
	return manifest, nil
}

func (m ContentManifest) Validate() error {
	if m.SchemaVersion != ContentManifestSchemaVersion || m.RootCID == "" {
		return ErrInvalidContentManifest
	}
	seen := make(map[string]struct{}, len(m.Entries))
	for _, entry := range m.Entries {
		if entry.Path == "" || strings.ContainsRune(entry.Path, 92) || path.IsAbs(entry.Path) ||
			path.Clean(entry.Path) != entry.Path || entry.Path == "." || entry.Path == ".." ||
			strings.HasPrefix(entry.Path, "../") || entry.MediaType == "" || entry.Size == 0 ||
			!validRawSHA256CID(string(entry.CID)) {
			return fmt.Errorf("%w: invalid entry %q", ErrInvalidContentManifest, entry.Path)
		}
		if _, exists := seen[entry.Path]; exists { return fmt.Errorf("%w: duplicate path %q", ErrInvalidContentManifest, entry.Path) }
		if _, _, err := mime.ParseMediaType(entry.MediaType); err != nil { return fmt.Errorf("%w: invalid media type %q", ErrInvalidContentManifest, entry.MediaType) }
		seen[entry.Path] = struct{}{}
	}
	return nil
}

// CanonicalBytes returns deterministic JSON independent of caller entry ordering.
func (m ContentManifest) CanonicalBytes() ([]byte, error) {
	if err := m.Validate(); err != nil { return nil, err }
	copyManifest := m
	copyManifest.Entries = append([]ContentEntry(nil), m.Entries...)
	sort.Slice(copyManifest.Entries, func(i, j int) bool { return copyManifest.Entries[i].Path < copyManifest.Entries[j].Path })
	return json.Marshal(copyManifest)
}

func (m ContentManifest) CID() (ContentManifestCID, error) {
	data, err := m.CanonicalBytes()
	if err != nil { return "", err }
	return ContentManifestCID(rawSHA256CID(data)), nil
}

func DecodeContentManifest(data []byte) (ContentManifest, error) {
	var manifest ContentManifest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil { return ContentManifest{}, fmt.Errorf("%w: %v", ErrInvalidContentManifest, err) }
	if err := manifest.Validate(); err != nil { return ContentManifest{}, err }
	canonical, err := manifest.CanonicalBytes()
	if err != nil || !bytes.Equal(canonical, data) { return ContentManifest{}, ErrInvalidContentManifest }
	return manifest, nil
}

func rawSHA256CID(data []byte) string {
	digest := sha256Digest(data)
	raw := make([]byte, 0, 36)
	raw = appendUvarint(raw, cidVersion1)
	raw = appendUvarint(raw, cidCodecRaw)
	raw = appendUvarint(raw, multihashSHA2_256)
	raw = appendUvarint(raw, uint64(len(digest)))
	raw = append(raw, digest...)
	return "b" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw))
}

func validRawSHA256CID(value string) bool {
	if len(value) < 2 || value[0] != 'b' || value != strings.ToLower(value) { return false }
	decoded, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(value[1:]))
	if err != nil { return false }
	index := 0
	read := func() (uint64, bool) {
		v, n := binary.Uvarint(decoded[index:])
		if n <= 0 { return 0, false }
		index += n
		return v, true
	}
	version, ok := read(); if !ok || version != cidVersion1 { return false }
	codec, ok := read(); if !ok || codec != cidCodecRaw { return false }
	hash, ok := read(); if !ok || hash != multihashSHA2_256 { return false }
	size, ok := read(); if !ok || size != 32 || len(decoded)-index != 32 { return false }
	canonical := "b" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(decoded))
	return canonical == value
}

func appendUvarint(dst []byte, value uint64) []byte {
	var buffer [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buffer[:], value)
	return append(dst, buffer[:n]...)
}

func sha256Digest(data []byte) []byte {
	sum := sha256.Sum256(data)
	return sum[:]
}


// ContentManifestTransition couples a content manifest with an optional ordinary
// state operation. Both are committed as one entity transition.
type ContentManifestTransition struct {
	Manifest ContentManifest
	Operation TransitionOperation
}

func (t ContentManifestTransition) Apply(state *MutableState) error {
	if t.Operation == nil { return nil }
	return t.Operation.Apply(state)
}

func (t ContentManifestTransition) ManifestForTransition() ContentManifest { return t.Manifest }

// ExpectedEntityVersion preserves LISPAI's snapshot binding through the manifest wrapper.
func (t ContentManifestTransition) ExpectedEntityVersion() (uint64, bool) {
	if bound, ok := t.Operation.(interface{ ExpectedEntityVersion() (uint64, bool) }); ok {
		return bound.ExpectedEntityVersion()
	}
	return 0, false
}

// StoreContentEntry writes immutable bytes first and returns the manifest entry
// that may be included in a later governed ContentManifestTransition.
func StoreContentEntry(ctx context.Context, store ContentBlockStore, logicalPath, mediaType string, content []byte) (ContentEntry, error) {
	if store == nil || logicalPath == "" || mediaType == "" || len(content) == 0 { return ContentEntry{}, ErrInvalidProposal }
	if _, _, err := mime.ParseMediaType(mediaType); err != nil { return ContentEntry{}, ErrInvalidContentManifest }
	cid, err := store.Put(ctx, content)
	if err != nil { return ContentEntry{}, err }
	return ContentEntry{Path:logicalPath, MediaType:mediaType, CID:cid, Size:uint64(len(content))}, nil
}
