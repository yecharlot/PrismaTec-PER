package per

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileContentStoreRejectsSymlinkedRootShardAndBlock(t *testing.T) {
	ctx := context.Background()
	data := []byte("immutable block")

	root := filepath.Join(t.TempDir(),"block-store")
	store, err := OpenFileContentStore(root)
	if err != nil { t.Fatal(err) }
	cid, err := store.Put(ctx,data)
	if err != nil { t.Fatal(err) }
	shard := filepath.Join(root,string(cid)[1:3])
	target := filepath.Join(shard,string(cid))
	outside := filepath.Join(t.TempDir(),"outside-block")
	if err := os.WriteFile(outside,data,0o600); err != nil { t.Fatal(err) }
	if err := os.Remove(target); err != nil { t.Fatal(err) }
	if err := os.Symlink(outside,target); err != nil { t.Skipf("symlinks unavailable: %v",err) }
	if _, err := store.Get(ctx,cid); err != ErrInvalidContentManifest { t.Fatalf("symlinked block read error=%v, want ErrInvalidContentManifest",err) }

	root2 := filepath.Join(t.TempDir(),"shard-store")
	store2, err := OpenFileContentStore(root2)
	if err != nil { t.Fatal(err) }
	cid2 := ContentCID(rawSHA256CID(data))
	shard2 := filepath.Join(root2,string(cid2)[1:3])
	outsideDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(outsideDir,string(cid2)),data,0o600); err != nil { t.Fatal(err) }
	if err := os.Symlink(outsideDir,shard2); err != nil { t.Skipf("directory symlinks unavailable: %v",err) }
	if _, err := store2.Get(ctx,cid2); err != ErrInvalidContentManifest { t.Fatalf("symlinked shard read error=%v, want ErrInvalidContentManifest",err) }

	root3 := filepath.Join(t.TempDir(),"root-store")
	store3, err := OpenFileContentStore(root3)
	if err != nil { t.Fatal(err) }
	cid3, err := store3.Put(ctx,data)
	if err != nil { t.Fatal(err) }
	realRoot := root3+"-real"
	if err := os.Rename(root3,realRoot); err != nil { t.Fatal(err) }
	if err := os.Symlink(realRoot,root3); err != nil { t.Skipf("root symlinks unavailable: %v",err) }
	if _, err := store3.Get(ctx,cid3); err != ErrInvalidContentManifest { t.Fatalf("symlinked root read error=%v, want ErrInvalidContentManifest",err) }
}

func TestRawContentCIDRequiresCanonicalLowercaseBase32(t *testing.T) {
	cid := rawSHA256CID([]byte("canonical"))
	if !validRawSHA256CID(cid) { t.Fatalf("generated CID %q should be valid",cid) }
	upperBody := "b"+strings.ToUpper(cid[1:])
	if validRawSHA256CID(upperBody) { t.Fatalf("non-canonical uppercase CID body %q accepted",upperBody) }
}
