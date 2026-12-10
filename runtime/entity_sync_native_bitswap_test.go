package per

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	datastore "github.com/ipfs/go-datastore"
	dssync "github.com/ipfs/go-datastore/sync"
	"github.com/libp2p/go-libp2p"
	dht "github.com/libp2p/go-libp2p-kad-dht"
	"github.com/libp2p/go-libp2p/core/peer"
)

// The provider's PER-specific block-exchange handler is removed after publish.
// Successful recovery therefore proves EntitySync used public Amino discovery
// and native Bitswap, while manifest authority and atomic DAG installation stay
// under PER's existing custody and validation rules.
func TestEntitySyncRecoversCompleteDAGThroughNativePublicBitswap(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	providerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer providerHost.Close()
	consumerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumerHost.Close()

	providerStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "provider-store"))
	if err != nil {
		t.Fatal(err)
	}
	defer providerStore.Close()
	consumerStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "consumer-store"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumerStore.Close()

	providerEngine, err := NewNativeBitswapEngine(providerHost, providerStore, 8)
	if err != nil {
		t.Fatal(err)
	}
	if err := providerEngine.Start(); err != nil {
		t.Fatal(err)
	}
	defer providerEngine.Close()

	providerRouter, err := NewPublicIPFSKademliaRouter(ctx, PublicIPFSKademliaConfig{
		Host: providerHost, Datastore: dssync.MutexWrap(datastore.NewMapDatastore()),
		Mode: dht.ModeServer,
	}, providerStore)
	if err != nil {
		t.Fatal(err)
	}
	defer providerRouter.Close()
	consumerRouter, err := NewPublicIPFSKademliaRouter(ctx, PublicIPFSKademliaConfig{
		Host: consumerHost, Datastore: dssync.MutexWrap(datastore.NewMapDatastore()),
		BootstrapPeers: []peer.AddrInfo{{ID: providerHost.ID(), Addrs: providerHost.Addrs()}},
		Mode:           dht.ModeServer,
	}, consumerStore)
	if err != nil {
		t.Fatal(err)
	}
	defer consumerRouter.Close()

	if err := consumerRouter.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	waitForPublicIPFSRoutingTable(t, ctx, consumerRouter)
	waitForPublicIPFSRoutingTable(t, ctx, providerRouter)

	root := RootCID("root:entity-sync-native-public-bitswap")
	providerConfig := ipfsConfig(providerStore)
	providerConfig.Identity.RootCID = root
	providerEntity, err := NewEntity(providerConfig)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := providerEntity.RequestTransition(ctx, TransitionRequest{
		ID: "native-bitswap-version-1", ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "1")
			return nil
		}),
	}); err != nil {
		t.Fatal(err)
	}
	providerSync, err := NewEntitySync(providerStore, providerHost, providerRouter)
	if err != nil {
		t.Fatal(err)
	}
	if err := providerSync.ProvideEntity(ctx, root); err != nil {
		t.Fatalf("publish entity DAG: %v", err)
	}
	// Remove the PER block-exchange protocol: only Bitswap can serve DAG blocks.
	providerHost.RemoveStreamHandler(blockExchangeProtocol)

	consumerEngine, err := NewNativeBitswapEngine(consumerHost, consumerStore, 8)
	if err != nil {
		t.Fatal(err)
	}
	defer consumerEngine.Close()
	authorizer, err := NewPeerIDAllowlist(providerHost.ID())
	if err != nil {
		t.Fatal(err)
	}
	consumerSync, err := NewEntitySyncWithNativeBitswap(consumerStore, consumerHost, consumerRouter, authorizer, consumerEngine)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := consumerSync.SyncEntity(ctx, root)
	if err != nil {
		t.Fatalf("recover entity DAG through native Bitswap: %v", err)
	}
	if manifest.Version != 1 {
		t.Fatalf("recovered manifest version=%d, want 1", manifest.Version)
	}
	records, err := consumerStore.LoadRecords(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Evidence.TransitionID != "native-bitswap-version-1" {
		t.Fatalf("recovered records=%+v", records)
	}
	if got := records[0].Snapshot.Data()["counter"]; got != "1" {
		t.Fatalf("recovered counter=%q, want 1", got)
	}
}

// TestEntitySyncRecoversMultiVersionCognitiveDAGThroughNativePublicBitswap
// exercises the complete recovery boundary: several signed transitions, outbox
// envelopes, cognitive evidence, and an AOS definition. The PER-specific block
// exchange protocol is removed before recovery, so DAG blocks must arrive via
// public Amino provider routing and native Bitswap.
func TestEntitySyncRecoversMultiVersionCognitiveDAGThroughNativePublicBitswap(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()

	providerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer providerHost.Close()
	consumerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumerHost.Close()

	providerStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "provider-store"))
	if err != nil {
		t.Fatal(err)
	}
	defer providerStore.Close()
	consumerStore, err := OpenIPFSStore(filepath.Join(t.TempDir(), "consumer-store"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumerStore.Close()

	providerEngine, err := NewNativeBitswapEngine(providerHost, providerStore, 8)
	if err != nil {
		t.Fatal(err)
	}
	if err := providerEngine.Start(); err != nil {
		t.Fatal(err)
	}
	defer providerEngine.Close()

	providerRouter, err := NewPublicIPFSKademliaRouter(ctx, PublicIPFSKademliaConfig{
		Host: providerHost, Datastore: dssync.MutexWrap(datastore.NewMapDatastore()),
		Mode: dht.ModeServer,
	}, providerStore)
	if err != nil {
		t.Fatal(err)
	}
	defer providerRouter.Close()
	consumerRouter, err := NewPublicIPFSKademliaRouter(ctx, PublicIPFSKademliaConfig{
		Host: consumerHost, Datastore: dssync.MutexWrap(datastore.NewMapDatastore()),
		BootstrapPeers: []peer.AddrInfo{{ID: providerHost.ID(), Addrs: providerHost.Addrs()}},
		Mode:           dht.ModeServer,
	}, consumerStore)
	if err != nil {
		t.Fatal(err)
	}
	defer consumerRouter.Close()
	if err := consumerRouter.Bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	waitForPublicIPFSRoutingTable(t, ctx, consumerRouter)
	waitForPublicIPFSRoutingTable(t, ctx, providerRouter)

	root := RootCID("root:entity-sync-native-public-bitswap-multiversion")
	config := ipfsConfig(providerStore)
	config.Identity.RootCID = root
	entity, err := NewEntity(config)
	if err != nil {
		t.Fatal(err)
	}

	observedAt := time.Now().UTC()
	evidenceCID, err := providerStore.PutBlock(ctx, []byte("native Bitswap cognitive evidence"))
	if err != nil {
		t.Fatal(err)
	}
	belief, err := NewCoreBelief(root, "shipment-native-sync", "status", "ready",
		CoreEpistemicAffirmed,
		[]CoreEvidenceRef{{CID: evidenceCID, SourceKind: "integration", SourceID: "native-bitswap-sync", ObservedAt: observedAt}},
		observedAt)
	if err != nil {
		t.Fatal(err)
	}
	beliefs := []CoreBelief{belief}
	evaluation, err := EvaluateMind(ctx, entity.Snapshot(), beliefs, []MindRule{{
		Rule: ZyrionRule{
			ID:         "native-bitswap-cognitive-proposal",
			Conditions: []ZyrionCondition{{Path: "counter", Operator: "eq", Expected: "0"}},
			ThenValue:  "accepted",
		},
		TargetPath: "decision",
	}}, MindOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(evaluation.Actions) == 0 {
		t.Fatal("cognitive evaluation produced no action")
	}
	cognitive, err := NewCognitiveRecord("native-bitswap-cognitive-v1", evaluation, beliefs, evaluation.Actions[0], observedAt)
	if err != nil {
		t.Fatal(err)
	}
	definition := validAOSManifestFixture()
	definition.RootCID = root
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: cognitive.TransitionID, ActorID: "owner", Capability: "aos:define", ExpectedVersion: 0,
		Operation: cognitionTestOperation{proposal: cognitive.AcceptedProposal},
		Cognition: &cognitive, AOSDefinition: &definition,
	}); err != nil {
		t.Fatal(err)
	}
	for version := uint64(1); version < 3; version++ {
		value := string(rune('0' + version + 1))
		_, err := entity.RequestTransition(ctx, TransitionRequest{
			ID: "native-bitswap-version-" + value, ActorID: "owner", Capability: "write",
			ExpectedVersion: version,
			Operation: testOperation(func(state *MutableState) error {
				state.Set("counter", value)
				return nil
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	providerSync, err := NewEntitySync(providerStore, providerHost, providerRouter)
	if err != nil {
		t.Fatal(err)
	}
	if err := providerSync.ProvideEntity(ctx, root); err != nil {
		t.Fatalf("publish complete multi-version entity DAG: %v", err)
	}
	// Leave the manifest endpoint available, but remove PER's private block
	// exchange. All commit, outbox, evidence, cognitive, and definition blocks
	// must be retrieved through native Bitswap.
	providerHost.RemoveStreamHandler(blockExchangeProtocol)

	consumerEngine, err := NewNativeBitswapEngine(consumerHost, consumerStore, 8)
	if err != nil {
		t.Fatal(err)
	}
	defer consumerEngine.Close()
	authorizer, err := NewPeerIDAllowlist(providerHost.ID())
	if err != nil {
		t.Fatal(err)
	}
	consumerSync, err := NewEntitySyncWithNativeBitswap(
		consumerStore, consumerHost, consumerRouter, authorizer, consumerEngine,
	)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := consumerSync.SyncEntity(ctx, root)
	if err != nil {
		t.Fatalf("recover complete entity DAG through native Bitswap: %v", err)
	}
	if manifest.Version != 3 {
		t.Fatalf("recovered manifest version=%d, want 3", manifest.Version)
	}
	records, err := consumerStore.LoadRecords(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 || records[0].Evidence.TransitionID != "native-bitswap-cognitive-v1" ||
		records[2].Evidence.TransitionID != "native-bitswap-version-3" {
		t.Fatalf("recovered transition history is incomplete or out of order: %+v", records)
	}
	if got := records[2].Snapshot.Data()["counter"]; got != "3" {
		t.Fatalf("recovered final counter=%q, want 3", got)
	}
	recoveredConfig := ipfsConfig(consumerStore)
	recoveredConfig.Identity.RootCID = root
	recovered, err := RecoverEntity(ctx, recoveredConfig)
	if err != nil {
		t.Fatalf("reopen recovered entity from its DAG: %v", err)
	}
	if recovered.Identity().RootCID != root || recovered.Snapshot().Version != 3 || len(recovered.History()) != 3 {
		t.Fatalf("recovered entity identity/history mismatch: root=%q version=%d history=%d",
			recovered.Identity().RootCID, recovered.Snapshot().Version, len(recovered.History()))
	}
	if cognitiveHistory := recovered.CognitiveHistory(); len(cognitiveHistory) != 1 ||
		cognitiveHistory[0].TransitionID != "native-bitswap-cognitive-v1" {
		t.Fatalf("cognitive evidence DAG was not recovered: %+v", cognitiveHistory)
	}
	if recovered.AOSDefinitionCID() == "" || recovered.AOSDefinitionCID() != entity.AOSDefinitionCID() {
		t.Fatalf("AOS definition was not recovered: source=%q recovered=%q",
			entity.AOSDefinitionCID(), recovered.AOSDefinitionCID())
	}
	pending, err := consumerStore.PendingCount(ctx)
	if err != nil || pending != 3 {
		t.Fatalf("recovered outbox pending=%d err=%v, want 3", pending, err)
	}
}
