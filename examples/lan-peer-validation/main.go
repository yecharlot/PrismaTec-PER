package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	datastore "github.com/ipfs/go-datastore"
	libp2p "github.com/libp2p/go-libp2p"
	libcrypto "github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	multiaddr "github.com/multiformats/go-multiaddr"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

type networkAssistFlags struct {
	autoNATv2      bool
	holePunching   bool
	natPortMapping bool
	relayPeers     []peer.AddrInfo
}

func (n *networkAssistFlags) register(flags *flag.FlagSet) {
	flags.BoolVar(&n.autoNATv2, "autonat-v2", false, "enable libp2p AutoNAT v2 reachability detection")
	flags.BoolVar(&n.holePunching, "hole-punching", false, "enable libp2p direct connection hole punching")
	flags.BoolVar(&n.natPortMapping, "nat-port-mapping", false, "request router-assisted NAT port mapping (for example UPnP/NAT-PMP)")
	flags.Func("relay-peer", "trusted Circuit Relay v2 peer multiaddress; may be repeated", func(value string) error {
		address, err := multiaddr.NewMultiaddr(value)
		if err != nil {
			return fmt.Errorf("invalid --relay-peer multiaddress: %w", err)
		}
		info, err := peer.AddrInfoFromP2pAddr(address)
		if err != nil {
			return fmt.Errorf("--relay-peer must end in /p2p/<peer-id>: %w", err)
		}
		n.relayPeers = append(n.relayPeers, *info)
		return nil
	})
}

func (n networkAssistFlags) options() ([]libp2p.Option, error) {
	return per.BuildPublicNetworkHostOptions(per.PublicNetworkHostConfig{
		EnableAutoNATv2:      n.autoNATv2,
		EnableHolePunching:   n.holePunching,
		EnableNATPortMapping: n.natPortMapping,
		RelayPeers:           n.relayPeers,
	})
}

type ownerAuthenticator struct{}

func (ownerAuthenticator) Authenticate(_ context.Context, actor string) error {
	if actor != "owner" {
		return fmt.Errorf("unauthenticated actor %q", actor)
	}
	return nil
}

type setCounter struct{ value string }

func (op setCounter) Apply(state *per.MutableState) error {
	state.Set("counter", op.value)
	return nil
}

func entityConfig(store *per.IPFSStore, root per.RootCID, nodeID, peerID string) per.Config {
	return per.Config{
		Identity:      per.Identity{RootCID: root, NodeID: per.NodeID(nodeID), PeerID: per.PeerID(peerID)},
		Authority:     per.NewAuthority("owner", nil),
		Authenticator: ownerAuthenticator{},
		Persister:     store,
		Outbox:        store,
	}
}

func loadOrCreateKey(path string) (libcrypto.PrivKey, error) {
	if path == "" {
		return nil, fmt.Errorf("key path is required")
	}
	if encoded, err := os.ReadFile(path); err == nil {
		return libcrypto.UnmarshalPrivateKey(encoded)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	privateKey, _, err := libcrypto.GenerateEd25519Key(rand.Reader)
	if err != nil {
		return nil, err
	}
	encoded, err := libcrypto.MarshalPrivateKey(privateKey)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		return nil, err
	}
	return privateKey, nil
}

func newDiscovery(h host.Host, mode string, providerID peer.ID, providerAddress string) (*per.PeerDiscovery, error) {
	switch mode {
	case "mdns":
		if providerAddress != "" {
			return nil, fmt.Errorf("--provider-addr is only valid with --discovery static")
		}
		return per.NewPeerDiscovery(h)
	case "static":
		if providerAddress == "" {
			if providerID != "" {
				return nil, fmt.Errorf("--provider-addr is required with --discovery static")
			}
			return per.NewStaticPeerDiscovery(h)
		}
		address, err := multiaddr.NewMultiaddr(providerAddress)
		if err != nil {
			return nil, fmt.Errorf("invalid --provider-addr: %w", err)
		}
		info, err := peer.AddrInfoFromP2pAddr(address)
		if err != nil {
			return nil, fmt.Errorf("provider address must end with /p2p/<peer-id>: %w", err)
		}
		if providerID == "" || info.ID != providerID {
			return nil, fmt.Errorf("--provider-addr PeerID does not match --provider")
		}
		return per.NewStaticPeerDiscovery(h, *info)
	default:
		return nil, fmt.Errorf("unsupported discovery mode %q; use mdns or static", mode)
	}
}

func runServe(args []string) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	storePath := flags.String("store", "./per-provider-data", "provider's persistent store directory")
	keyPath := flags.String("key", "./per-provider.key", "persistent libp2p private key file")
	rootValue := flags.String("root", "", "stable entity RootCID label")
	nodeID := flags.String("node", "provider-node", "provider NodeID")
	listen := flags.String("listen", "/ip4/0.0.0.0/tcp/4001", "libp2p listen multiaddress")
	discoveryMode := flags.String("discovery", "mdns", "peer discovery mode: mdns or static")
	var networkAssist networkAssistFlags
	networkAssist.register(flags)
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *rootValue == "" {
		return fmt.Errorf("--root is required")
	}

	ctx := context.Background()
	store, err := per.OpenIPFSStore(*storePath)
	if err != nil {
		return err
	}
	defer store.Close()

	privateKey, err := loadOrCreateKey(*keyPath)
	if err != nil {
		return err
	}
	assistOptions, err := networkAssist.options()
	if err != nil {
		return err
	}
	hostOptions := []libp2p.Option{libp2p.Identity(privateKey), libp2p.ListenAddrStrings(*listen)}
	hostOptions = append(hostOptions, assistOptions...)
	host, err := libp2p.New(hostOptions...)
	if err != nil {
		return err
	}
	defer host.Close()

	discovery, err := newDiscovery(host, *discoveryMode, "", "")
	if err != nil {
		return err
	}
	defer discovery.Close()

	root := per.RootCID(*rootValue)
	config := entityConfig(store, root, *nodeID, host.ID().String())
	_, err = store.EntityManifest(ctx, root)
	var entity *per.Entity
	if errors.Is(err, datastore.ErrNotFound) {
		entity, err = per.NewEntity(config)
		if err == nil {
			_, err = entity.RequestTransition(ctx, per.TransitionRequest{
				ID: "lan-probe-initial", ActorID: "owner", Capability: "write",
				ExpectedVersion: 0, Operation: setCounter{value: "1"},
			})
		}
	} else if err == nil {
		entity, err = per.RecoverEntity(ctx, config)
	}
	if err != nil {
		return err
	}

	syncer, err := per.NewEntitySync(store, host, discovery)
	if err != nil {
		return err
	}
	if err := syncer.ProvideEntity(ctx, root); err != nil {
		return err
	}

	fmt.Printf("ROLE=provider\nROOTCID=%s\nPEERID=%s\nVERSION=%d\n", root, host.ID(), entity.Snapshot().Version)
	for _, addr := range host.Addrs() {
		fmt.Printf("MULTIADDR=%s/p2p/%s\n", addr, host.ID())
	}
	fmt.Println("Commands: advance [value] | status | quit")
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "quit", "exit":
			return nil
		case "status":
			snapshot := entity.Snapshot()
			fmt.Printf("VERSION=%d COUNTER=%s\n", snapshot.Version, valueOrEmpty(snapshot, "counter"))
		case "advance":
			snapshot := entity.Snapshot()
			value := fmt.Sprint(snapshot.Version + 1)
			if len(fields) > 1 {
				value = fields[1]
			}
			_, err := entity.RequestTransition(ctx, per.TransitionRequest{
				ID:      fmt.Sprintf("lan-probe-%d-%d", snapshot.Version+1, time.Now().UnixNano()),
				ActorID: "owner", Capability: "write", ExpectedVersion: snapshot.Version,
				Operation: setCounter{value: value},
			})
			if err != nil {
				fmt.Printf("TRANSITION_ERROR=%v\n", err)
				continue
			}
			if err := syncer.ProvideEntity(ctx, root); err != nil {
				fmt.Printf("ANNOUNCE_ERROR=%v\n", err)
				continue
			}
			fmt.Printf("PUBLISHED_VERSION=%d COUNTER=%s\n", entity.Snapshot().Version, value)
		default:
			fmt.Println("Unknown command. Use advance [value], status, or quit.")
		}
	}
	return scanner.Err()
}

func valueOrEmpty(snapshot per.Snapshot, key string) string {
	value, _ := snapshot.Value(key)
	return value
}

func runSync(args []string) error {
	flags := flag.NewFlagSet("sync", flag.ContinueOnError)
	storePath := flags.String("store", "./per-consumer-data", "consumer's persistent store directory")
	rootValue := flags.String("root", "", "entity RootCID label")
	providerValue := flags.String("provider", "", "authorized provider PeerID printed by serve")
	nodeID := flags.String("node", "consumer-node", "consumer NodeID")
	listen := flags.String("listen", "/ip4/0.0.0.0/tcp/4002", "libp2p listen multiaddress")
	discoveryMode := flags.String("discovery", "mdns", "peer discovery mode: mdns or static")
	providerAddress := flags.String("provider-addr", "", "complete reachable provider multiaddress ending in /p2p/<PeerID> (static mode)")
	var networkAssist networkAssistFlags
	networkAssist.register(flags)
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *rootValue == "" || *providerValue == "" {
		return fmt.Errorf("--root and --provider are required")
	}
	providerID, err := peer.Decode(*providerValue)
	if err != nil {
		return fmt.Errorf("invalid provider PeerID: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	store, err := per.OpenIPFSStore(*storePath)
	if err != nil {
		return err
	}
	defer store.Close()

	privateKey, _, err := libcrypto.GenerateEd25519Key(rand.Reader)
	if err != nil {
		return err
	}
	assistOptions, err := networkAssist.options()
	if err != nil {
		return err
	}
	hostOptions := []libp2p.Option{libp2p.Identity(privateKey), libp2p.ListenAddrStrings(*listen)}
	hostOptions = append(hostOptions, assistOptions...)
	host, err := libp2p.New(hostOptions...)
	if err != nil {
		return err
	}
	defer host.Close()

	discovery, err := newDiscovery(host, *discoveryMode, providerID, *providerAddress)
	if err != nil {
		return err
	}
	defer discovery.Close()

	authorizer, err := per.NewPeerIDAllowlist(providerID)
	if err != nil {
		return err
	}
	syncer, err := per.NewEntitySyncWithCustodyAuthorizer(store, host, discovery, authorizer)
	if err != nil {
		return err
	}
	root := per.RootCID(*rootValue)
	manifest, err := syncer.SyncEntity(ctx, root)
	if err != nil {
		return err
	}
	recovered, err := per.RecoverEntity(ctx, entityConfig(store, root, *nodeID, host.ID().String()))
	if err != nil {
		return err
	}
	snapshot := recovered.Snapshot()
	fmt.Printf("SYNC_OK=true\nROOTCID=%s\nVERSION=%d\nCOUNTER=%s\nHISTORY=%d\nPROVIDER=%s\n",
		manifest.RootCID, snapshot.Version, valueOrEmpty(snapshot, "counter"),
		len(recovered.History()), providerID)
	return nil
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: lan-peer-validation <serve|sync> [flags]")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "serve":
		err = runServe(os.Args[2:])
	case "sync":
		err = runSync(os.Args[2:])
	default:
		err = fmt.Errorf("unknown mode %q; use serve or sync", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ERROR:", err)
		os.Exit(1)
	}
}
