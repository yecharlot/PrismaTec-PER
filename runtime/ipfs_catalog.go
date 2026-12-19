package per

import (
	"context"
	"sort"
	"strings"

	datastore "github.com/ipfs/go-datastore"
	query "github.com/ipfs/go-datastore/query"
)

// ListPinnedBlocks returns locally pinned CIDs in deterministic order.
// Each returned CID is re-read and verified before it is included, so stale
// pin markers and corrupt blocks are surfaced as errors rather than advertised.
func (s *IPFSStore) ListPinnedBlocks(ctx context.Context) ([]string, error) {
	if s == nil || s.db == nil {
		return nil, ErrInvalidConfig
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	results, err := s.db.Query(ctx, query.Query{Prefix: "/ipfs/pins"})
	if err != nil {
		return nil, err
	}
	defer results.Close()

	var cids []string
	for result := range results.Next() {
		if result.Error != nil {
			return nil, result.Error
		}
		cid := strings.TrimPrefix(result.Entry.Key, "/ipfs/pins/")
		if cid == "" || strings.Contains(cid, "/") {
			continue
		}
		if _, err := s.GetBlock(ctx, cid); err != nil {
			return nil, err
		}
		cids = append(cids, cid)
	}
	sort.Strings(cids)
	return cids, nil
}

// Ensure the datastore import remains explicit in this extension file's API
// contract: pins are indexed through the same datastore used by IPFSStore.
var _ datastore.Batching = (datastore.Batching)(nil)
