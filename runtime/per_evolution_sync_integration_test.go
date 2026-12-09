package per

import (
	"context"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
)

// TestPERGeneEvolutionSyncRecoveryAndContinuation composes the cognitive
// approval, bounded AOS Gene effect, immutable definition DAG, peer sync,
// process recovery, and a subsequent authorized transition on the receiving
// node. It proves continuity without transferring or recreating RootCID.
func TestPERGeneEvolutionSyncRecoveryAndContinuation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	entity, beliefs, providerStore, manifest := aosGeneFixture(t)
	defer providerStore.Close()
	registry := registerAOSGeneSet(t)
	evaluation := approvedAOSGeneEvaluation(t, entity, manifest, beliefs)
	plan, err := PrepareAOSGenePlan(ctx, entity, manifest, registry,
		"alset:org:worker:1", "inventory.commit", evaluation, beliefs,
		"per-e2e-gene-evolution")
	if err != nil {
		t.Fatalf("prepare Mind/Zyrion-approved Gene operation: %v", err)
	}
	request, err := plan.TransitionRequest("owner", "write")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, request); err != nil {
		t.Fatalf("commit Gene operation through PER: %v", err)
	}

	root := entity.Identity().RootCID
	definitionCID := entity.AOSDefinitionCID()
	if root == "" || definitionCID == "" {
		t.Fatalf("missing committed identity/definition: root=%q definition=%q", root, definitionCID)
	}
	if got, ok := entity.Snapshot().Value("decision"); !ok || got != "committed" {
		t.Fatalf("Gene result=%q present=%v, want committed", got, ok)
	}
	if history := entity.CognitiveHistory(); len(history) != 1 ||
		history[0].TransitionID != "per-e2e-gene-evolution" {
		t.Fatalf("Gene cognition not committed: %+v", history)
	}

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

	consumerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer consumerStore.Close()

	providerRouting := testContentRouting{}
	consumerRouting := testContentRouting{providers: []peer.AddrInfo{{
		ID: providerHost.ID(), Addrs: providerHost.Addrs(),
	}}}
	providerSync, err := NewEntitySync(providerStore, providerHost, providerRouting)
	if err != nil {
		t.Fatal(err)
	}
	custodyPolicy, err := NewPeerIDAllowlist(providerHost.ID())
	if err != nil {
		t.Fatal(err)
	}
	consumerSync, err := NewEntitySyncWithCustodyAuthorizer(
		consumerStore, consumerHost, consumerRouting, custodyPolicy,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := providerSync.ProvideEntity(ctx, root); err != nil {
		t.Fatalf("announce committed entity: %v", err)
	}
	remoteManifest, err := consumerSync.SyncEntity(ctx, root)
	if err != nil {
		t.Fatalf("sync committed entity DAG: %v", err)
	}
	if remoteManifest.RootCID != root || remoteManifest.Version != 2 {
		t.Fatalf("synced manifest=(%s,%d), want (%s,2)",
			remoteManifest.RootCID, remoteManifest.Version, root)
	}

	recovered, err := RecoverEntity(ctx, ipfsConfig(consumerStore))
	if err != nil {
		t.Fatalf("recover entity in receiving process: %v", err)
	}
	if recovered.Identity().RootCID != root || recovered.Snapshot().Version != 2 {
		t.Fatalf("recovered identity/version=(%s,%d), want (%s,2)",
			recovered.Identity().RootCID, recovered.Snapshot().Version, root)
	}
	if got, ok := recovered.Snapshot().Value("decision"); !ok || got != "committed" {
		t.Fatalf("recovered Gene state=%q present=%v, want committed", got, ok)
	}
	if recovered.AOSDefinitionCID() != definitionCID {
		t.Fatalf("recovered definition CID=%q, want %q", recovered.AOSDefinitionCID(), definitionCID)
	}
	cognitiveHistory := recovered.CognitiveHistory()
	if len(cognitiveHistory) != 1 || cognitiveHistory[0].TransitionID != "per-e2e-gene-evolution" {
		t.Fatalf("recovered cognitive provenance=%+v", cognitiveHistory)
	}

	// The receiving process continues the same entity through the same
	// authority/version gate; recovery does not mint a new identity or grant.
	if _, err := recovered.RequestTransition(ctx, TransitionRequest{
		ID: "per-e2e-recovered-continuation", ActorID: "owner", Capability: "write",
		ExpectedVersion: 2,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("continuation", "authorized")
			return nil
		}),
	}); err != nil {
		t.Fatalf("authorized evolution after recovery: %v", err)
	}
	if recovered.Identity().RootCID != root || recovered.Snapshot().Version != 3 {
		t.Fatalf("continued entity identity/version=(%s,%d), want (%s,3)",
			recovered.Identity().RootCID, recovered.Snapshot().Version, root)
	}
	if got, ok := recovered.Snapshot().Value("continuation"); !ok || got != "authorized" {
		t.Fatalf("continuation state=%q present=%v, want authorized", got, ok)
	}
}
