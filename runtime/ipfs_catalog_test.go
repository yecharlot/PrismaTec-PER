package per

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
)

func TestListPinnedBlocksReturnsSortedVerifiedLocalCIDs(t *testing.T) {
	store := openIPFSStoreAt(t, filepath.Join(t.TempDir(), "catalog"))
	ctx := context.Background()
	second, err := store.PutBlock(ctx, []byte("second"))
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.PutBlock(ctx, []byte("first"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.ListPinnedBlocks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{first, second}
	if first > second {
		want = []string{second, first}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("catalog=%v, want %v", got, want)
	}
}
