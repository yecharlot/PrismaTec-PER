package per

import (
	"context"
	"encoding/json"
	"testing"

	datastore "github.com/ipfs/go-datastore"
)

// collectEntityDAGBlocksForTest materializes the exact immutable dependency
// closure consumed by InstallEntityDAG, without copying mutable store indexes.
func collectEntityDAGBlocksForTest(t *testing.T, ctx context.Context, store *IPFSStore, manifest EntityManifest) map[string][]byte {
	t.Helper()
	blocks := make(map[string][]byte)
	current := manifest.HeadCommitCID
	for current != "" {
		if _, exists := blocks[current]; exists {
			t.Fatalf("commit cycle while collecting test DAG at %s", current)
		}
		payload, err := store.GetBlock(ctx, current)
		if err != nil {
			t.Fatalf("read commit %s: %v", current, err)
		}
		blocks[current] = payload
		var commit entityCommit
		if err := json.Unmarshal(payload, &commit); err != nil {
			t.Fatalf("decode commit %s: %v", current, err)
		}
		dependencies := []string{commit.ContentCID, commit.OutboxCID}
		dependencies = append(dependencies, commit.CognitiveCIDs...)
		if commit.AOSDefinitionCID != "" {
			dependencies = append(dependencies, commit.AOSDefinitionCID)
		}
		for _, dependency := range dependencies {
			if _, exists := blocks[dependency]; exists {
				continue
			}
			content, err := store.GetBlock(ctx, dependency)
			if err != nil {
				t.Fatalf("read dependency %s: %v", dependency, err)
			}
			blocks[dependency] = content
		}
		current = commit.PreviousCommitCID
	}
	return blocks
}

func TestInstallEntityDAGFailurePreservesPriorHeadAndIndexes(t *testing.T) {
	ctx := context.Background()
	providerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer providerStore.Close()
	consumerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer consumerStore.Close()

	const root RootCID = "root:atomic-dag-install"
	config := ipfsConfig(providerStore)
	config.Identity.RootCID = root
	entity, err := NewEntity(config)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "atomic-dag-v1", ActorID: "owner", Capability: "write", ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "1")
			return nil
		}),
	}); err != nil {
		t.Fatal(err)
	}
	versionOne, err := providerStore.EntityManifest(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if err := consumerStore.InstallEntityDAG(ctx, versionOne,
		collectEntityDAGBlocksForTest(t, ctx, providerStore, versionOne)); err != nil {
		t.Fatalf("install initial version: %v", err)
	}

	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID: "atomic-dag-v2", ActorID: "owner", Capability: "write", ExpectedVersion: 1,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("counter", "2")
			return nil
		}),
	}); err != nil {
		t.Fatal(err)
	}
	versionTwo, err := providerStore.EntityManifest(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	incomplete := collectEntityDAGBlocksForTest(t, ctx, providerStore, versionTwo)
	var headCommit entityCommit
	if err := json.Unmarshal(incomplete[versionTwo.HeadCommitCID], &headCommit); err != nil {
		t.Fatal(err)
	}
	delete(incomplete, headCommit.OutboxCID)

	if err := consumerStore.InstallEntityDAG(ctx, versionTwo, incomplete); err == nil {
		t.Fatal("incomplete DAG was installed")
	}
	localManifest, err := consumerStore.EntityManifest(ctx, root)
	if err != nil {
		t.Fatalf("read local manifest after rejected install: %v", err)
	}
	if localManifest.Version != versionOne.Version || localManifest.HeadCommitCID != versionOne.HeadCommitCID {
		t.Fatalf("failed install changed local head: got version=%d head=%s, want version=%d head=%s",
			localManifest.Version, localManifest.HeadCommitCID, versionOne.Version, versionOne.HeadCommitCID)
	}
	records, err := consumerStore.LoadRecords(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Evidence.TransitionID != "atomic-dag-v1" {
		t.Fatalf("failed install changed local records: %+v", records)
	}
	if _, err := consumerStore.GetBlock(ctx, versionTwo.HeadCommitCID); err == nil || err == datastore.ErrNotFound {
		// The failed batch must not leave the new head commit in the destination.
		if err == nil {
			t.Fatal("failed install persisted a partial commit block")
		}
	}

	if err := consumerStore.InstallEntityDAG(ctx, versionTwo,
		collectEntityDAGBlocksForTest(t, ctx, providerStore, versionTwo)); err != nil {
		t.Fatalf("complete DAG could not be installed after rejected partial transfer: %v", err)
	}
	recovered, err := RecoverEntity(ctx, func() Config {
		cfg := ipfsConfig(consumerStore)
		cfg.Identity.RootCID = root
		return cfg
	}())
	if err != nil {
		t.Fatalf("recover after complete retry: %v", err)
	}
	if recovered.Snapshot().Version != 2 {
		t.Fatalf("recovered version=%d, want 2", recovered.Snapshot().Version)
	}
	if value, _ := recovered.Snapshot().Value("counter"); value != "2" {
		t.Fatalf("recovered counter=%q, want 2", value)
	}
}
