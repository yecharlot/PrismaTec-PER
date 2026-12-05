package per

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestContentManifestCIDIsCanonicalAndVersionBound(t *testing.T) {
	ctx := context.Background()
	store, err := OpenFileContentStore(filepath.Join(t.TempDir(), "blocks"))
	if err != nil { t.Fatal(err) }
	block, err := store.Put(ctx, []byte("persistent content"))
	if err != nil { t.Fatal(err) }
	a, err := NewContentManifest("root:content", 3, []ContentEntry{
		{Path:"zeta/data.txt", MediaType:"text/plain", CID:block, Size:18},
		{Path:"alpha/data.txt", MediaType:"text/plain", CID:block, Size:18},
	})
	if err != nil { t.Fatal(err) }
	b, err := NewContentManifest("root:content", 3, []ContentEntry{
		{Path:"alpha/data.txt", MediaType:"text/plain", CID:block, Size:18},
		{Path:"zeta/data.txt", MediaType:"text/plain", CID:block, Size:18},
	})
	if err != nil { t.Fatal(err) }
	cidA, err := a.CID(); if err != nil { t.Fatal(err) }
	cidB, err := b.CID(); if err != nil { t.Fatal(err) }
	if cidA != cidB { t.Fatalf("canonical CIDs differ: %s != %s", cidA, cidB) }
	next, err := NewContentManifest("root:content", 4, a.Entries)
	if err != nil { t.Fatal(err) }
	cidNext, err := next.CID(); if err != nil { t.Fatal(err) }
	if cidA == cidNext { t.Fatal("entity version did not affect manifest CID") }
	encoded, err := a.CanonicalBytes(); if err != nil { t.Fatal(err) }
	decoded, err := DecodeContentManifest(encoded); if err != nil { t.Fatal(err) }
	roundTrip, err := decoded.CID(); if err != nil { t.Fatal(err) }
	if roundTrip != cidA { t.Fatalf("round-trip CID = %s, want %s", roundTrip, cidA) }
}

func TestFileContentStoreVerifiesAddressedBytes(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "blocks")
	store, err := OpenFileContentStore(root)
	if err != nil { t.Fatal(err) }
	content := []byte("immutable block")
	cid, err := store.Put(ctx, content)
	if err != nil { t.Fatal(err) }
	got, err := store.Get(ctx, cid)
	if err != nil { t.Fatal(err) }
	if string(got) != string(content) { t.Fatalf("content = %q", got) }
	path := filepath.Join(root, string(cid)[1:3], string(cid))
	if err := os.WriteFile(path, []byte("tampered"), 0o600); err != nil { t.Fatal(err) }
	if _, err := store.Get(ctx, cid); err == nil { t.Fatal("tampered content was accepted") }
}

func TestContentManifestRejectsUnsafeAndDuplicatePaths(t *testing.T) {
	cid := ContentManifestCID(rawSHA256CID([]byte("x")))
	for _, entries := range [][]ContentEntry{
		{{Path:"../escape", MediaType:"text/plain", CID:cid, Size:1}},
		{{Path:"a", MediaType:"text/plain", CID:cid, Size:1}, {Path:"a", MediaType:"text/plain", CID:cid, Size:1}},
		{{Path:"/absolute", MediaType:"text/plain", CID:cid, Size:1}},
	} {
		if _, err := NewContentManifest("root:invalid", 1, entries); err == nil { t.Fatalf("accepted invalid entries: %#v", entries) }
	}
}
