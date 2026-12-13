package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	datastore "github.com/ipfs/go-datastore"
	libp2p "github.com/libp2p/go-libp2p"
	libcrypto "github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
	multiaddr "github.com/multiformats/go-multiaddr"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

type localOwnerAuthenticator struct{}

func (localOwnerAuthenticator) Authenticate(_ context.Context, actor string) error {
	if actor != "owner" {
		return fmt.Errorf("unauthenticated actor %q", actor)
	}
	return nil
}

type initializeEntity struct{}

func (initializeEntity) Apply(state *per.MutableState) error {
	state.Set("node_status", "initialized")
	return nil
}

func entityConfig(store *per.IPFSStore, root per.RootCID, nodeID, peerID string) per.Config {
	return per.Config{
		Identity:      per.Identity{RootCID: root, NodeID: per.NodeID(nodeID), PeerID: per.PeerID(peerID)},
		Authority:     per.NewAuthority("owner", nil),
		Authenticator: localOwnerAuthenticator{},
		Persister:     store,
		Outbox:        store,
	}
}

func loadOrCreateKey(path string) (libcrypto.PrivKey, error) {
	encoded, err := os.ReadFile(path)
	if err == nil {
		return libcrypto.UnmarshalPrivateKey(encoded)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	key, _, err := libcrypto.GenerateEd25519Key(rand.Reader)
	if err != nil {
		return nil, err
	}
	encoded, err = libcrypto.MarshalPrivateKey(key)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

func loadOrCreateAdminToken(path string) (string, bool, error) {
	if token, err := os.ReadFile(path); err == nil {
		value := strings.TrimSpace(string(token))
		if len(value) < 43 || value != string(token) {
			return "", false, fmt.Errorf("invalid admin token file %q", path)
		}
		if err := os.Chmod(path, 0o600); err != nil {
			return "", false, err
		}
		return value, false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", false, err
	}
	token, err := per.GenerateAdminToken()
	if err != nil {
		return "", false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", false, err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", false, err
	}
	_, writeErr := file.WriteString(token)
	closeErr := file.Close()
	if writeErr != nil {
		return "", false, writeErr
	}
	if closeErr != nil {
		return "", false, closeErr
	}
	return token, true, nil
}

func requireLoopback(address string) error {
	hostName, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("invalid --admin-listen address: %w", err)
	}
	ip := net.ParseIP(strings.Trim(hostName, "[]"))
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("--admin-listen must use a loopback IP (127.0.0.1 or [::1])")
	}
	return nil
}

func peerIDs(values []string) []string {
	sort.Strings(values)
	return values
}

func adminSnapshot(entity *per.Entity, h host.Host, root per.RootCID) per.AdminSnapshotFunc {
	return func(context.Context) (per.AdminStatus, error) {
		connected := make([]string, 0)
		for _, id := range h.Network().Peers() {
			connected = append(connected, id.String())
		}
		known := make([]string, 0)
		for _, id := range h.Peerstore().Peers() {
			if id != h.ID() {
				known = append(known, id.String())
			}
		}
		snapshot := entity.Snapshot()
		return per.AdminStatus{
			Identity:       entity.Identity(),
			Version:        snapshot.Version,
			HistoryLength:  len(entity.History()),
			ConnectedPeers: peerIDs(connected),
			KnownPeers:     peerIDs(known),
			RootCIDs:       []per.RootCID{root},
			ObservedAt:     time.Now().UTC(),
		}, nil
	}
}


func configureDiscovery(h host.Host, mode string, addresses []string) (*per.PeerDiscovery, error) {
	peers := make([]peer.AddrInfo, 0, len(addresses))
	for _, raw := range addresses {
		address, err := multiaddr.NewMultiaddr(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid --peer multiaddress: %w", err)
		}
		info, err := peer.AddrInfoFromP2pAddr(address)
		if err != nil {
			return nil, fmt.Errorf("--peer must end in /p2p/<peer-id>: %w", err)
		}
		peers = append(peers, *info)
	}
	switch mode {
	case "mdns":
		if len(peers) != 0 {
			return nil, fmt.Errorf("--peer is only valid with --discovery static")
		}
		return per.NewPeerDiscovery(h)
	case "static":
		return per.NewStaticPeerDiscovery(h, peers...)
	default:
		return nil, fmt.Errorf("unsupported --discovery %q; use mdns or static", mode)
	}
}

func run() error {
	flags := flag.NewFlagSet("per-node", flag.ContinueOnError)
	storePath := flags.String("store", "./per-node-data", "persistent PER store directory")
	keyPath := flags.String("key", "./per-node.key", "persistent libp2p private key")
	rootValue := flags.String("root", "", "stable entity RootCID label (required)")
	nodeID := flags.String("node", "android-node-1", "local custodian NodeID")
	p2pListen := flags.String("p2p-listen", "/ip4/0.0.0.0/tcp/4001", "libp2p listen multiaddress")
	adminListen := flags.String("admin-listen", "127.0.0.1:8788", "local admin HTTP address; loopback only")
	discoveryMode := flags.String("discovery", "mdns", "peer discovery mode: mdns or static")
	var peerAddresses []string
	flags.Func("peer", "static peer multiaddress ending in /p2p/<peer-id>; repeatable", func(value string) error {
		peerAddresses = append(peerAddresses, value)
		return nil
	})
	tokenPath := flags.String("admin-token-file", "./per-admin.token", "owner-only bearer token file")
	if err := flags.Parse(os.Args[1:]); err != nil {
		return err
	}
	if *rootValue == "" {
		return fmt.Errorf("--root is required")
	}
	if err := requireLoopback(*adminListen); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	store, err := per.OpenIPFSStore(*storePath)
	if err != nil {
		return err
	}
	defer store.Close()

	privateKey, err := loadOrCreateKey(*keyPath)
	if err != nil {
		return err
	}
	h, err := libp2p.New(libp2p.Identity(privateKey), libp2p.ListenAddrStrings(*p2pListen))
	if err != nil {
		return err
	}
	defer h.Close()

	discovery, err := configureDiscovery(h, *discoveryMode, peerAddresses)
	if err != nil {
		return err
	}
	defer discovery.Close()

	root := per.RootCID(*rootValue)
	config := entityConfig(store, root, *nodeID, h.ID().String())
	_, manifestErr := store.EntityManifest(ctx, root)
	var entity *per.Entity
	switch {
	case errors.Is(manifestErr, datastore.ErrNotFound):
		entity, err = per.NewEntity(config)
		if err == nil {
			_, err = entity.RequestTransition(ctx, per.TransitionRequest{
				ID: "node-genesis", ActorID: "owner", Capability: "write",
				ExpectedVersion: 0, Operation: initializeEntity{},
			})
		}
	case manifestErr == nil:
		entity, err = per.RecoverEntity(ctx, config)
	default:
		err = manifestErr
	}
	if err != nil {
		return err
	}

	syncer, err := per.NewEntitySync(store, h, discovery)
	if err != nil {
		return err
	}
	if err := syncer.ProvideEntity(ctx, root); err != nil {
		return err
	}

	token, created, err := loadOrCreateAdminToken(*tokenPath)
	if err != nil {
		return err
	}
	handler, err := per.NewAdminHandler(token, adminSnapshot(entity, h, root))
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr:              *adminListen,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	serverErrors := make(chan error, 1)
	go func() {
		serverErrors <- server.ListenAndServe()
	}()

	fmt.Printf("PER_NODE=ready\nROOTCID=%s\nNODEID=%s\nPEERID=%s\nVERSION=%d\n", root, *nodeID, h.ID(), entity.Snapshot().Version)
	for _, address := range h.Addrs() {
		fmt.Printf("P2P_MULTIADDR=%s/p2p/%s\n", address, h.ID())
	}
	fmt.Printf("ADMIN_URL=http://%s/\nADMIN_TOKEN_FILE=%s\n", *adminListen, *tokenPath)
	if created {
		fmt.Println("ADMIN_TOKEN_CREATED=true (read it from the protected token file; it is never printed here)")
	}
	fmt.Println("The admin UI is read-only. Stop with Ctrl-C.")

	select {
	case <-ctx.Done():
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "PER_NODE_ERROR:", err)
		os.Exit(1)
	}
}
