package per

import (
	"context"
	"fmt"

	cid "github.com/ipfs/go-cid"
	datastore "github.com/cockroachdb/pebble/v2"
	"github.com/ipfs/go-datastore"
	pebbleds "github.com/ipfs/go-ds-pebble"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/routing"
)


 // OpenPublicIPFSDHTDatastore opens a dedicated, synchronously persisted Pebble
 // datastore for public IPFS provider records and routing metadata. It is
 // separate from IPFSStore's immutable block data and remains caller-owned.
 func OpenPublicIPFSDHTDatastore(path string) (datastore.Batching, error) {
 	if path == "" {
 		return nil, ErrInvalidConfig
 	}
 	store, err := pebbleds.NewDatastore(path, pebbleds.WithPebbleWriteOptions(pebble.Sync))
 	if err != nil {
 		return nil, fmt.Errorf("per: open public IPFS DHT datastore: %w", err)
 	}
 	return store, nil
 }

// PublicIPFSKademliaConfig configures the standard public Amino IPFS DHT.
// The host and datastore are supplied by the node owner and are not closed by
// this router. The datastore must be durable and dedicated to DHT state.
type PublicIPFSKademliaConfig struct {
	Host           host.Host
	Datastore      datastore.Batching
	BootstrapPeers []peer.AddrInfo
	// UseDefaultBootstrapPeers opts into the standard libp2p public IPFS bootstrap set.
	// Explicit BootstrapPeers and this flag are mutually exclusive.
	UseDefaultBootstrapPeers bool
	Mode                     dht.ModeOpt
}

// PublicIPFSKademliaRouter combines the standard public IPFS Amino DHT with
// PER's public-only provider policy. It shares the caller's libp2p host; it
// never creates a second network identity or a PER-specific DHT namespace.
type PublicIPFSKademliaRouter struct {
	dht    *dht.IpfsDHT
	policy *PublicIPFSProviderRouting
}

// NewPublicIPFSKademliaRouter creates a standard IPFS-compatible Kademlia DHT.
// It deliberately leaves ProtocolPrefix and Validator at the library defaults
// (Amino protocol and standard IPFS record validators). PER ANS records belong
// to the separate /prismatec-per DHT and must never be injected here.
func NewPublicIPFSKademliaRouter(
	ctx context.Context,
	cfg PublicIPFSKademliaConfig,
	store *IPFSStore,
) (*PublicIPFSKademliaRouter, error) {
	if ctx == nil || cfg.Host == nil || cfg.Datastore == nil || store == nil {
		return nil, fmt.Errorf("%w: public IPFS DHT requires host, durable datastore, and PER block store", ErrInvalidConfig)
	}
	bootstrapPeers, err := publicIPFSBootstrapPeers(cfg)
	if err != nil {
		return nil, err
	}
	node, err := dht.New(ctx, cfg.Host,
		dht.Datastore(cfg.Datastore),
		dht.BootstrapPeers(bootstrapPeers...),
		dht.Mode(cfg.Mode),
	)
	if err != nil {
		return nil, fmt.Errorf("per: create public IPFS DHT: %w", err)
	}
	policy, err := NewPublicIPFSProviderRouting(node, store, cfg.Host.ID(), defaultCommunicationMaxProviders)
	if err != nil {
		_ = node.Close()
		return nil, err
	}
	return &PublicIPFSKademliaRouter{dht: node, policy: policy}, nil
}

// Bootstrap starts/refreshes the public Amino DHT routing table.
func (r *PublicIPFSKademliaRouter) Bootstrap(ctx context.Context) error {
	if r == nil || r.dht == nil || ctx == nil {
		return ErrInvalidConfig
	}
	return r.dht.Bootstrap(ctx)
}

// Provide announces only locally stored public blocks through the standard
// IPFS provider-record mechanism.
func (r *PublicIPFSKademliaRouter) Provide(ctx context.Context, key cid.Cid, announce bool) error {
	if r == nil || r.policy == nil {
		return ErrInvalidConfig
	}
	return r.policy.Provide(ctx, key, announce)
}

// FindProvidersAsync uses public Amino DHT provider records but applies PER's
// private-CID disclosure guard, result cap, and peer deduplication.
func (r *PublicIPFSKademliaRouter) FindProvidersAsync(ctx context.Context, key cid.Cid, count int) <-chan peer.AddrInfo {
	if r == nil || r.policy == nil {
		out := make(chan peer.AddrInfo)
		close(out)
		return out
	}
	return r.policy.FindProvidersAsync(ctx, key, count)
}

// Close stops DHT-owned goroutines and handlers. The caller still owns and
// must separately close the supplied libp2p host and both datastores.
func (r *PublicIPFSKademliaRouter) Close() error {
	if r == nil || r.dht == nil {
		return nil
	}
	return r.dht.Close()
}

var _ routing.ContentRouting = (*PublicIPFSKademliaRouter)(nil)

func publicIPFSBootstrapPeers(cfg PublicIPFSKademliaConfig) ([]peer.AddrInfo, error) {
	if cfg.UseDefaultBootstrapPeers {
		if len(cfg.BootstrapPeers) != 0 {
			return nil, fmt.Errorf("%w: choose explicit or default public IPFS bootstrap peers, not both", ErrInvalidConfig)
		}
		peers := dht.GetDefaultBootstrapPeerAddrInfos()
		if len(peers) == 0 {
			return nil, fmt.Errorf("%w: public IPFS bootstrap peer set is empty", ErrInvalidConfig)
		}
		return peers, nil
	}
	return append([]peer.AddrInfo(nil), cfg.BootstrapPeers...), nil
}
