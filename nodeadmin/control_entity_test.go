package nodeadmin

import (
	"context"
	"path/filepath"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestControlEntityCommitsAndRecoversLispAIProposals(t *testing.T) {
	ctx := context.Background()
	store, err := per.OpenIPFSStore(filepath.Join(t.TempDir(), "blocks"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	entity, err := RecoverControlEntity(ctx, store, "12D3KooWTestPeer", "stable-test-seed")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := entity.Snapshot()
	result, err := evaluateLispWithMemory(ctx, `(recordar "runtime.flag" "active")`, snapshot.Data())
	if err != nil {
		t.Fatal(err)
	}
	evidence, err := entity.RequestTransition(ctx, per.TransitionRequest{
		ID: "test-lispai-transition-1", ActorID: ControlActorID,
		Capability: "lispai:mutate", ExpectedVersion: snapshot.Version,
		Operation: lispProposalOperation{Proposals: result.Proposals},
	})
	if err != nil {
		t.Fatal(err)
	}
	if evidence.ToVersion != 1 {
		t.Fatalf("committed version=%d, want 1", evidence.ToVersion)
	}
	value, ok := entity.Snapshot().Value("runtime.flag")
	if !ok || value != `"active"` {
		t.Fatalf("committed state value=%q, exists=%v", value, ok)
	}

	recovered, err := RecoverControlEntity(ctx, store, "12D3KooWTestPeer", "stable-test-seed")
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Identity().RootCID != entity.Identity().RootCID {
		t.Fatal("control entity RootCID changed during recovery")
	}
	if recovered.Snapshot().Version != 1 {
		t.Fatalf("recovered version=%d, want 1", recovered.Snapshot().Version)
	}
	if got, ok := recovered.Snapshot().Value("runtime.flag"); !ok || got != `"active"` {
		t.Fatalf("recovered state value=%q, exists=%v", got, ok)
	}
}

func TestControlEntityRequiresStableSeedAndStore(t *testing.T) {
	if _, err := RecoverControlEntity(context.Background(), nil, "peer", "seed"); err == nil {
		t.Fatal("nil datastore unexpectedly accepted")
	}
	if _, err := RecoverControlEntity(context.Background(), nil, "", ""); err == nil {
		t.Fatal("empty identity inputs unexpectedly accepted")
	}
}
