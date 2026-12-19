package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/libp2p/go-libp2p/core/peer"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// custodyAuthorizerFromEnv parses PER_PROVIDER_CUSTODY_ALLOWLIST as
// rootCID=peerID[,peerID];rootCID2=peerID. An unset policy denies recovery
// while still allowing this node to publish entities it already stores.
func custodyAuthorizerFromEnv(raw string) (per.CustodyAuthorizer, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return per.CustodyAuthorizerFunc(func(ctx context.Context, root per.RootCID, custodian peer.ID) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			return fmt.Errorf("%w: set PER_PROVIDER_CUSTODY_ALLOWLIST for this RootCID", per.ErrCustodyUnauthorized)
		}), nil
	}

	members := make(map[per.RootCID][]peer.ID)
	for _, entry := range strings.Split(raw, ";") {
		parts := strings.SplitN(strings.TrimSpace(entry), "=", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
			return nil, fmt.Errorf("invalid custody allowlist entry %q; expected rootCID=peerID[,peerID]", entry)
		}
		root := per.RootCID(strings.TrimSpace(parts[0]))
		if _, exists := members[root]; exists {
			return nil, fmt.Errorf("duplicate RootCID in custody allowlist: %s", root)
		}
		for _, rawPeer := range strings.Split(parts[1], ",") {
			id, err := peer.Decode(strings.TrimSpace(rawPeer))
			if err != nil {
				return nil, fmt.Errorf("invalid custody PeerID for RootCID %s: %w", root, err)
			}
			members[root] = append(members[root], id)
		}
	}
	return per.NewRootScopedCustodyAllowlist(members)
}
