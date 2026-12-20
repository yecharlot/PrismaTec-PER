package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	cidlib "github.com/ipfs/go-cid"
	datastore "github.com/ipfs/go-datastore"
	libp2p "github.com/libp2p/go-libp2p"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	libcrypto "github.com/libp2p/go-libp2p/core/crypto"
	arkeamcp "github.com/yecharlot/PrismaTec-PER/arkea/mcp"
	nodeadmin "github.com/yecharlot/PrismaTec-PER/nodeadmin"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const probePayload = "PrismaTec PER local laptop node connectivity probe."

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	seed := strings.TrimSpace(os.Getenv("PER_PROVIDER_IDENTITY_SEED"))
	if seed == "" {
		return errors.New("PER_PROVIDER_IDENTITY_SEED is required; run scripts/run-local-per-node.sh to create a persistent local identity")
	}
	sum := sha256.Sum256([]byte(seed))
	identity, err := libcrypto.UnmarshalEd25519PrivateKey(ed25519.NewKeyFromSeed(sum[:]))
	if err != nil {
		return fmt.Errorf("derive stable PER PeerID: %w", err)
	}

	dataDir := strings.TrimSpace(os.Getenv("PER_PROVIDER_DATA_DIR"))
	if dataDir == "" {
		dataDir = filepath.Join(".per-node", "data")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}

	relayPeers, err := parseRelayPeers(os.Getenv("PER_PROVIDER_RELAY_PEERS"))
	if err != nil {
		return err
	}
	hostOptions, err := per.BuildPublicNetworkHostOptions(per.PublicNetworkHostConfig{
		EnableAutoNATv2: true, EnableHolePunching: true, EnableNATPortMapping: true,
		RelayPeers: relayPeers,
	})
	if err != nil {
		return fmt.Errorf("configure network assistance: %w", err)
	}

	announceAddresses := strings.TrimSpace(os.Getenv("PER_PROVIDER_ANNOUNCE_ADDRS"))
	var listenAddresses []string
	if strings.EqualFold(strings.TrimSpace(os.Getenv("PER_PROVIDER_RENDER_WSS")), "true") {
		renderPort := strings.TrimSpace(os.Getenv("PORT"))
		if renderPort == "" {
			renderPort = "10000"
		}
		var renderAddress string
		listenAddresses, renderAddress, err = renderWebSocketListenConfig(renderPort, os.Getenv("RENDER_EXTERNAL_HOSTNAME"))
		if err != nil {
			return err
		}
		if announceAddresses == "" {
			announceAddresses = renderAddress
		} else {
			announceAddresses += ";" + renderAddress
		}
		log.Printf("PER_LOCAL_NODE_TRANSPORT=render-websocket public_address=%s", renderAddress)
	} else {
		listenAddresses, err = nodeListenAddresses(os.Getenv("PER_PROVIDER_LISTEN_PORT"))
		if err != nil {
			return err
		}
	}
	options := []libp2p.Option{
		libp2p.Identity(identity),
		libp2p.ListenAddrStrings(listenAddresses...),
	}
	options = append(options, hostOptions...)
	announceOption, err := providerAnnounceAddressOption(announceAddresses)
	if err != nil {
		return err
	}
	if announceOption != nil {
		options = append(options, announceOption)
		log.Printf("PER_LOCAL_NODE_ANNOUNCE_ADDRS=operator_override_enabled")
	}
	h, err := libp2p.New(options...)
	if err != nil {
		return fmt.Errorf("create local PER libp2p host: %w", err)
	}
	defer h.Close()

	dhtNamespace := strings.TrimSpace(os.Getenv("PER_PROVIDER_DHT_NAMESPACE"))
	if dhtNamespace == "" {
		dhtNamespace = "dht-" + h.ID().String()
	}

	storageEndpoint := strings.TrimSpace(os.Getenv("PER_PROVIDER_STORAGE_ENDPOINT"))
	storageToken := strings.TrimSpace(os.Getenv("PER_PROVIDER_STORAGE_TOKEN"))
	if (storageEndpoint == "") != (storageToken == "") {
		return errors.New("PER_PROVIDER_STORAGE_ENDPOINT and PER_PROVIDER_STORAGE_TOKEN must be configured together")
	}

	storageMode := strings.ToLower(strings.TrimSpace(os.Getenv("PER_PROVIDER_STORAGE_MODE")))
	if storageMode == "" {
		storageMode = "pebble"
	}
	if storageMode != "pebble" && storageMode != "cloudflare" && storageMode != "mirror" {
		return fmt.Errorf("PER_PROVIDER_STORAGE_MODE must be pebble, cloudflare, or mirror")
	}
	if storageMode != "pebble" && (storageEndpoint == "" || storageToken == "") {
		return errors.New("Cloudflare storage modes require PER_PROVIDER_STORAGE_ENDPOINT and PER_PROVIDER_STORAGE_TOKEN")
	}

	var store *per.IPFSStore
	var dhtStore datastore.Batching
	switch storageMode {
	case "pebble":
		store, err = per.OpenIPFSStore(filepath.Join(dataDir, "blocks"))
	case "cloudflare":
		var blockDatastore datastore.Batching
		blockDatastore, err = per.NewCloudflareDatastore(storageEndpoint, storageToken, "blocks")
		if err == nil {
			store, err = per.OpenIPFSStoreWithDatastore(ctx, blockDatastore)
		}
	case "mirror":
		var authority datastore.Batching
		authority, err = per.NewCloudflareDatastore(storageEndpoint, storageToken, "blocks")
		if err == nil && strings.EqualFold(strings.TrimSpace(os.Getenv("PER_PROVIDER_STORAGE_SEED_FROM_PEBBLE")), "true") {
			var source datastore.Batching
			source, err = per.OpenPebbleDatastore(filepath.Join(dataDir, "blocks"))
			if err == nil {
				var report per.DatastoreMigrationReport
				report, err = per.MigrateMissingDatastoreKeys(ctx, source, authority)
				_ = source.Close()
				if err == nil {
					log.Printf("PER_LOCAL_NODE_BLOCK_MIGRATION copied=%d already_present=%d", report.Copied, report.Present)
				}
			}
		}
		if err == nil {
			store, err = per.OpenMirroredIPFSStore(ctx, filepath.Join(dataDir, "blocks"), authority)
		}
	}
	if err != nil {
		return fmt.Errorf("open PER block store (mode=%s): %w", storageMode, err)
	}

	dhtMode := strings.ToLower(strings.TrimSpace(os.Getenv("PER_PROVIDER_DHT_STORAGE_MODE")))
	if dhtMode == "" {
		dhtMode = "pebble"
	}
	if dhtMode != "pebble" && dhtMode != "cloudflare" && dhtMode != "mirror" {
		_ = store.Close()
		return fmt.Errorf("PER_PROVIDER_DHT_STORAGE_MODE must be pebble, cloudflare, or mirror")
	}
	if dhtMode != "pebble" && (storageEndpoint == "" || storageToken == "") {
		_ = store.Close()
		return errors.New("Cloudflare DHT storage modes require PER_PROVIDER_STORAGE_ENDPOINT and PER_PROVIDER_STORAGE_TOKEN")
	}
	switch dhtMode {
	case "pebble":
		dhtStore, err = per.OpenPublicIPFSDHTDatastore(filepath.Join(dataDir, "dht"))
	case "cloudflare":
		dhtStore, err = per.NewCloudflareDatastore(storageEndpoint, storageToken, dhtNamespace)
	case "mirror":
		var authority datastore.Batching
		authority, err = per.NewCloudflareDatastore(storageEndpoint, storageToken, dhtNamespace)
		if err == nil && strings.EqualFold(strings.TrimSpace(os.Getenv("PER_PROVIDER_STORAGE_SEED_FROM_PEBBLE")), "true") {
			var source datastore.Batching
			source, err = per.OpenPublicIPFSDHTDatastore(filepath.Join(dataDir, "dht"))
			if err == nil {
				var report per.DatastoreMigrationReport
				report, err = per.MigrateMissingDatastoreKeys(ctx, source, authority)
				_ = source.Close()
				if err == nil {
					log.Printf("PER_LOCAL_NODE_DHT_MIGRATION copied=%d already_present=%d", report.Copied, report.Present)
				}
			}
		}
		if err == nil {
			var replica datastore.Batching
			replica, err = per.OpenPublicIPFSDHTDatastore(filepath.Join(dataDir, "dht"))
			if err == nil {
				dhtStore, err = per.NewMirroredDatastore(authority, replica)
			}
		}
	}
	if err != nil {
		_ = store.Close()
		return fmt.Errorf("open public Amino DHT datastore (mode=%s): %w", dhtMode, err)
	}
	log.Printf("PER_LOCAL_NODE_BLOCK_STORAGE=%s DHT_STORAGE=%s", strings.ToUpper(storageMode), strings.ToUpper(dhtMode))
	defer store.Close()
	defer dhtStore.Close()

	discovery, err := per.NewPeerDiscovery(h)
	if err != nil {
		return fmt.Errorf("start PER LAN discovery: %w", err)
	}
	defer discovery.Close()

	engine, err := per.NewNativeBitswapEngine(h, store, 2)
	if err != nil {
		return fmt.Errorf("create Bitswap engine: %w", err)
	}
	if err := engine.Start(); err != nil {
		return fmt.Errorf("start Bitswap engine: %w", err)
	}
	defer engine.Close()

	router, err := per.NewPublicIPFSKademliaRouter(ctx, per.PublicIPFSKademliaConfig{
		Host: h, Datastore: dhtStore, UseDefaultBootstrapPeers: true, Mode: dht.ModeAutoServer,
	}, store)
	if err != nil {
		return fmt.Errorf("create public IPFS Amino DHT router: %w", err)
	}
	defer router.Close()

	communication, err := per.NewCommunicationIntelligence(h, router)
	if err != nil {
		return fmt.Errorf("configure public CID provider discovery: %w", err)
	}
	publicFetcher, err := per.NewNativeBitswapFetcher(engine, communication.ProbePublicCID)
	if err != nil {
		return fmt.Errorf("configure public Bitswap retrieval: %w", err)
	}

	probeCID, err := store.PutBlock(ctx, []byte(probePayload))
	if err != nil {
		return fmt.Errorf("persist local connectivity probe: %w", err)
	}

	log.Printf("PER_LOCAL_NODE_START peer=%s data_dir=%s bitswap_concurrency=2", h.ID(), dataDir)
	for _, addr := range h.Addrs() {
		log.Printf("PER_LOCAL_NODE_ADDRESS %s/p2p/%s", addr, h.ID())
	}
	log.Printf("PER_LOCAL_NODE_DHT=PUBLIC_AMINO MODE=AUTO_SERVER LAN_DISCOVERY=MDNS")

	adminToken := strings.TrimSpace(os.Getenv("PER_ADMIN_TOKEN"))
	mcpToken := strings.TrimSpace(os.Getenv("PER_MCP_TOKEN"))
	if adminToken != "" || mcpToken != "" {
		if adminToken == "" || mcpToken == "" {
			return errors.New("PER_ADMIN_TOKEN and PER_MCP_TOKEN must be configured together")
		}
		appAuthorizer, authErr := per.NewANSRecordAuthorizer(store)
		if authErr != nil {
			return fmt.Errorf("configure production ANS owner authorizer: %w", authErr)
		}
		ansRegistry, err := per.NewANSRegistryWithAuthorizer(store, appAuthorizer)
		if err != nil {
			return fmt.Errorf("configure local ANS registry: %w", err)
		}
		var ansGlobal *per.ANSGlobalDiscovery
		ansBootstrapPeers, peerErr := parseRelayPeers(os.Getenv("PER_ANS_BOOTSTRAP_PEERS"))
		if peerErr != nil {
			return fmt.Errorf("parse PER_ANS_BOOTSTRAP_PEERS: %w", peerErr)
		}
		if len(ansBootstrapPeers) > 0 {
			ansDHTStore, openErr := per.OpenPublicIPFSDHTDatastore(filepath.Join(dataDir, "ans-dht"))
			if openErr != nil {
				return fmt.Errorf("open dedicated ANS Kademlia datastore: %w", openErr)
			}
			defer ansDHTStore.Close()
			ansRouter, routerErr := per.NewANSKademliaRouter(ctx, per.ANSKademliaConfig{Host: h, Datastore: ansDHTStore, BootstrapPeers: ansBootstrapPeers, Mode: dht.ModeAutoServer})
			if routerErr != nil {
				return fmt.Errorf("create PER ANS Kademlia router: %w", routerErr)
			}
			defer ansRouter.Close()
			if routerErr = ansRouter.Bootstrap(ctx); routerErr != nil {
				return fmt.Errorf("bootstrap PER ANS Kademlia router: %w", routerErr)
			}
			ansGlobal, routerErr = per.NewANSGlobalDiscovery(ansRegistry, ansRouter)
			if routerErr != nil {
				return fmt.Errorf("configure global ANS discovery: %w", routerErr)
			}
			log.Printf("PER_ANS_GLOBAL=enabled bootstrap_peers=%d protocol=%s datastore=%s", len(ansBootstrapPeers), per.ANSKademliaProtocolPrefix, filepath.Join(dataDir, "ans-dht"))
		} else {
			log.Printf("PER_ANS_GLOBAL=disabled reason=PER_ANS_BOOTSTRAP_PEERS_not_configured")
		}
		ansNetworkID := strings.TrimSpace(os.Getenv("PER_PROVIDER_NETWORK_ID"))
		if ansNetworkID == "" {
			ansNetworkID = dhtNamespace
		}
		adminEntity, err := nodeadmin.RecoverControlEntity(ctx, store, h.ID().String(), seed)
		if err != nil {
			return fmt.Errorf("recover PER node control entity: %w", err)
		}
		custodyAuthorizer, err := custodyAuthorizerFromEnv(os.Getenv("PER_PROVIDER_CUSTODY_ALLOWLIST"))
		if err != nil {
			return fmt.Errorf("configure RootCID custody policy: %w", err)
		}
		entitySync, err := per.NewEntitySyncWithCustodyAuthorizerAndPublicBlockFetcher(
			store, h, router, custodyAuthorizer, publicFetcher,
		)
		if err != nil {
			return fmt.Errorf("configure RootCID entity synchronization: %w", err)
		}
		if strings.TrimSpace(os.Getenv("PER_PROVIDER_CUSTODY_ALLOWLIST")) == "" {
			log.Printf("PER_ENTITY_SYNC_RECOVERY=fail-closed reason=custody_allowlist_not_configured")
		} else {
			log.Printf("PER_ENTITY_SYNC_RECOVERY=enabled custody_policy=root_scoped_allowlist")
		}
		admin, err := nodeadmin.New(nodeadmin.Config{
			Host: h, Router: router, Store: store, Entity: adminEntity,
			PublicCIDProber: communication, PublicBlockFetcher: publicFetcher, EntitySync: entitySync,
			ANSRegistry: ansRegistry, ANSNetworkID: ansNetworkID, ANSGlobal: ansGlobal,
			ActorID: nodeadmin.ControlActorID, DataDir: dataDir,
			StorageMode: storageMode, DHTStorageMode: dhtMode,
			AdminToken: adminToken, MCPToken: mcpToken,
			AllowedOrigin: strings.TrimSpace(os.Getenv("PER_ADMIN_ALLOWED_ORIGIN")),
			StartedAt:     time.Now().UTC(),
		})
		if err != nil {
			return fmt.Errorf("configure PER node management: %w", err)
		}
		adminAddress := strings.TrimSpace(os.Getenv("PER_ADMIN_HTTP_ADDR"))
		if adminAddress == "" {
			adminAddress = "127.0.0.1:8788"
		}
		if err := validateAdminListenAddress(adminAddress); err != nil {
			return err
		}
		listener, err := net.Listen("tcp", adminAddress)
		if err != nil {
			return fmt.Errorf("listen for PER node management on %s: %w", adminAddress, err)
		}
		adminHTTP := &http.Server{
			Handler:           admin.MCPHandler(admin.Handler(), arkeamcp.NewServer()),
			ReadHeaderTimeout: 5 * time.Second,
			IdleTimeout:       60 * time.Second,
		}
		go func() {
			<-ctx.Done()
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = adminHTTP.Shutdown(shutdownCtx)
		}()
		go func() {
			if err := adminHTTP.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Printf("PER_ADMIN_HTTP_ERROR error=%v", err)
			}
		}()
		log.Printf("PER_ADMIN_HTTP_READY address=%s dashboard=/ mcp=/mcp", adminAddress)

		// Application serving is a separate, opt-in listener. It never mounts
		// the administrative dashboard or MCP routes.
		appAddress := strings.TrimSpace(os.Getenv("PER_APP_HTTP_ADDR"))
		if appAddress == "" {
			log.Printf("PER_APP_HTTP_DISABLED reason=PER_APP_HTTP_ADDR_not_configured")
		} else {
			appScope := per.ANSScope(strings.ToLower(strings.TrimSpace(os.Getenv("PER_APP_ANS_SCOPE"))))
			var resolve per.ANSResolveFunc
			appNetworkID := ""
			switch appScope {
			case per.ANSScopeGlobal:
				if ansGlobal == nil {
					return errors.New("PER_APP_ANS_SCOPE=global requires PER_ANS_BOOTSTRAP_PEERS")
				}
				resolve = func(resolveCtx context.Context, _ per.ANSScope, _ string, name string) (per.ANSRecord, error) {
					return ansGlobal.Resolve(resolveCtx, name)
				}
			case per.ANSScopeLocal:
				appNetworkID = ansNetworkID
				resolve = func(resolveCtx context.Context, scope per.ANSScope, networkID, name string) (per.ANSRecord, error) {
					return ansRegistry.Resolve(resolveCtx, scope, networkID, name)
				}
			default:
				return errors.New("PER_APP_ANS_SCOPE must be explicitly set to local or global when PER_APP_HTTP_ADDR is enabled")
			}
			appHandler, handlerErr := per.NewANSHTTPHandlerWithResolver(
				resolve, store, appAuthorizer, appScope, appNetworkID,
			)
			if handlerErr != nil {
				return fmt.Errorf("configure production ANS application handler: %w", handlerErr)
			}
			appListener, listenErr := net.Listen("tcp", appAddress)
			if listenErr != nil {
				return fmt.Errorf("listen for PER applications on %s: %w", appAddress, listenErr)
			}
			appHTTP := &http.Server{
				Handler:           appHandler,
				ReadHeaderTimeout: 5 * time.Second,
				ReadTimeout:       15 * time.Second,
				WriteTimeout:      30 * time.Second,
				IdleTimeout:       60 * time.Second,
				MaxHeaderBytes:    1 << 20,
			}
			defer func() {
				shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				_ = appHTTP.Shutdown(shutdownCtx)
			}()
			go func() {
				if serveErr := appHTTP.Serve(appListener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
					log.Printf("PER_APP_HTTP_ERROR error=%v", serveErr)
				}
			}()
			log.Printf("PER_APP_HTTP_READY address=%s scope=%s route=/w/{name}.app.ans admin_listener_separate=true", appAddress, appScope)
		}
	} else {
		log.Printf("PER_ADMIN_HTTP_DISABLED reason=PER_ADMIN_TOKEN_and_PER_MCP_TOKEN_not_configured")
		if strings.TrimSpace(os.Getenv("PER_APP_HTTP_ADDR")) != "" {
			return errors.New("PER_APP_HTTP_ADDR requires PER_ADMIN_TOKEN and PER_MCP_TOKEN so ANS services can be initialized")
		}
	}
	if len(relayPeers) == 0 {
		log.Printf("PER_LOCAL_NODE_RELAY=not_configured; direct connectivity depends on NAT/firewall")
	} else {
		log.Printf("PER_LOCAL_NODE_RELAY_CANDIDATES=%d", len(relayPeers))
	}

	retry := time.NewTicker(20 * time.Second)
	defer retry.Stop()
	reprovide := time.NewTicker(12 * time.Hour)
	defer reprovide.Stop()
	announced := false
	for {
		if !announced {
			announceCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
			err := router.BootstrapAndWait(announceCtx)
			if err == nil {
				err = router.Provide(announceCtx, mustCID(probeCID), true)
			}
			cancel()
			if err != nil {
				log.Printf("PER_LOCAL_NODE_DHT_PENDING error=%v", err)
			} else {
				announced = true
				log.Printf("PER_LOCAL_NODE_DHT_READY peer=%s cid=%s routing_peers=%d", h.ID(), probeCID, router.RoutingTableSize())
			}
		}

		select {
		case <-ctx.Done():
			log.Printf("PER_LOCAL_NODE_STOP peer=%s", h.ID())
			return nil
		case <-retry.C:
		case <-reprovide.C:
			if announced {
				announceCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
				err := router.Provide(announceCtx, mustCID(probeCID), true)
				cancel()
				if err != nil {
					log.Printf("PER_LOCAL_NODE_REPROVIDE_FAILED error=%v", err)
				} else {
					log.Printf("PER_LOCAL_NODE_REPROVIDE_OK cid=%s", probeCID)
				}
			}
		}
	}
}

func mustCID(value string) cidlib.Cid {
	decoded, err := cidlib.Decode(value)
	if err != nil {
		panic(err)
	}
	return decoded
}

func validateAdminListenAddress(address string) error {
	hostName, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("invalid PER_ADMIN_HTTP_ADDR %q: %w", address, err)
	}
	if hostName == "localhost" {
		return nil
	}
	ip := net.ParseIP(hostName)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("PER_ADMIN_HTTP_ADDR must bind to loopback only, got %q", address)
	}
	return nil
}
