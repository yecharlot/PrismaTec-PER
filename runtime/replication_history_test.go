package per

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

func TestHTTPHistorySynchronizationIsSignedResumableAndIdempotent(t *testing.T) {
	ctx := context.Background()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	sourceStore, err := OpenFileStore(filepath.Join(t.TempDir(), "source.jsonl"))
	if err != nil { t.Fatal(err) }
	defer sourceStore.Close()
	config := Config{
		Identity: Identity{RootCID:"root:history-sync", NodeID:"node:source", PeerID:"peer:source"},
		Authority: NewAuthority("owner", map[string][]string{"worker":{"write"}}),
		Initial: map[string]string{"quantity":"10"},
		Authenticator:&testAuthenticator{}, Persister:sourceStore, Replicator:&testReplicator{},
	}
	entity, err := NewEntity(config)
	if err != nil { t.Fatal(err) }
	if _, err := entity.RequestTransition(ctx, validRequest("sync-1", 0, setValue("quantity","11"))); err != nil { t.Fatal(err) }
	if _, err := entity.RequestTransition(ctx, validRequest("sync-2", 1, setValue("quantity","12"))); err != nil { t.Fatal(err) }

	receiver, err := NewHTTPRecordReceiver(HTTPRecordReceiverConfig{
		Store:sourceStore,
		TrustedNodeKeys:map[NodeID]ed25519.PublicKey{"node:source":publicKey},
		NodeID:"node:source", PrivateKey:privateKey,
	})
	if err != nil { t.Fatal(err) }
	server := httptest.NewServer(receiver)
	defer server.Close()

	targetStore, err := OpenFileStore(filepath.Join(t.TempDir(), "target.jsonl"))
	if err != nil { t.Fatal(err) }
	defer targetStore.Close()
	synchronizer, err := NewHTTPHistorySynchronizer(HTTPHistorySynchronizerConfig{
		Endpoint:server.URL+ReplicationHistoryHTTPPath, SourceNodeID:"node:source",
		SourcePublicKey:publicKey, Store:targetStore, AllowInsecureHTTP:true,
	})
	if err != nil { t.Fatal(err) }
	appended, err := synchronizer.Sync(ctx, "root:history-sync")
	if err != nil { t.Fatalf("first history sync: %v", err) }
	if appended != 3 { t.Fatalf("first sync appended %d records, want 3", appended) }
	appended, err = synchronizer.Sync(ctx, "root:history-sync")
	if err != nil { t.Fatalf("repeated history sync: %v", err) }
	if appended != 0 { t.Fatalf("repeated sync appended %d records, want 0", appended) }
	sourceHistory, err := sourceStore.Load(ctx, "root:history-sync")
	if err != nil { t.Fatal(err) }
	targetHistory, err := targetStore.Load(ctx, "root:history-sync")
	if err != nil { t.Fatal(err) }
	if len(sourceHistory) != len(targetHistory) { t.Fatalf("source history=%d target history=%d", len(sourceHistory), len(targetHistory)) }
	for i := range sourceHistory {
		if !recordsEqual(sourceHistory[i], targetHistory[i]) { t.Fatalf("history record %d differs after synchronization", i) }
	}
}

func TestHTTPHistorySynchronizationRejectsDivergentLocalPrefix(t *testing.T) {
	ctx := context.Background()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	sourceStore, err := OpenFileStore(filepath.Join(t.TempDir(), "source.jsonl"))
	if err != nil { t.Fatal(err) }
	defer sourceStore.Close()
	sourceConfig := Config{
		Identity:Identity{RootCID:"root:divergent-history",NodeID:"node:source",PeerID:"peer:source"},
		Authority:NewAuthority("owner",map[string][]string{"worker":{"write"}}),
		Initial:map[string]string{"value":"source"},Authenticator:&testAuthenticator{},
		Persister:sourceStore,Replicator:&testReplicator{},
	}
	if _, err := NewEntity(sourceConfig); err != nil { t.Fatal(err) }
	receiver, err := NewHTTPRecordReceiver(HTTPRecordReceiverConfig{
		Store:sourceStore,TrustedNodeKeys:map[NodeID]ed25519.PublicKey{"node:source":publicKey},
		NodeID:"node:source",PrivateKey:privateKey,
	})
	if err != nil { t.Fatal(err) }
	server := httptest.NewServer(receiver)
	defer server.Close()

	localStore, err := OpenFileStore(filepath.Join(t.TempDir(), "local.jsonl"))
	if err != nil { t.Fatal(err) }
	defer localStore.Close()
	localConfig := sourceConfig
	localConfig.Initial = map[string]string{"value":"different"}
	localConfig.Persister = localStore
	if _, err := NewEntity(localConfig); err != nil { t.Fatal(err) }
	synchronizer, err := NewHTTPHistorySynchronizer(HTTPHistorySynchronizerConfig{
		Endpoint:server.URL+ReplicationHistoryHTTPPath,SourceNodeID:"node:source",
		SourcePublicKey:publicKey,Store:localStore,AllowInsecureHTTP:true,
	})
	if err != nil { t.Fatal(err) }
	if _, err := synchronizer.Sync(ctx,"root:divergent-history"); !errors.Is(err,ErrHistoryDivergence) {
		t.Fatalf("divergent history error = %v, want ErrHistoryDivergence",err)
	}
}

func TestHTTPHistorySynchronizationRejectsWrongPinnedKey(t *testing.T) {
	ctx := context.Background()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	wrongKey, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	sourceStore, err := OpenFileStore(filepath.Join(t.TempDir(), "source.jsonl"))
	if err != nil { t.Fatal(err) }
	defer sourceStore.Close()
	config := Config{
		Identity:Identity{RootCID:"root:wrong-history-key",NodeID:"node:source",PeerID:"peer:source"},
		Authority:NewAuthority("owner",map[string][]string{"worker":{"write"}}),
		Initial:map[string]string{"value":"source"},Authenticator:&testAuthenticator{},
		Persister:sourceStore,Replicator:&testReplicator{},
	}
	if _, err := NewEntity(config); err != nil { t.Fatal(err) }
	receiver, err := NewHTTPRecordReceiver(HTTPRecordReceiverConfig{
		Store:sourceStore,TrustedNodeKeys:map[NodeID]ed25519.PublicKey{"node:source":publicKey},
		NodeID:"node:source",PrivateKey:privateKey,
	})
	if err != nil { t.Fatal(err) }
	server := httptest.NewServer(receiver)
	defer server.Close()
	localStore, err := OpenFileStore(filepath.Join(t.TempDir(),"local.jsonl"))
	if err != nil { t.Fatal(err) }
	defer localStore.Close()
	synchronizer, err := NewHTTPHistorySynchronizer(HTTPHistorySynchronizerConfig{
		Endpoint:server.URL+ReplicationHistoryHTTPPath,SourceNodeID:"node:source",
		SourcePublicKey:wrongKey,Store:localStore,AllowInsecureHTTP:true,
	})
	if err != nil { t.Fatal(err) }
	if _, err := synchronizer.Sync(ctx,"root:wrong-history-key"); !errors.Is(err, ErrInvalidHistorySignature) {
		t.Fatalf("invalid pinned source key error = %v, want ErrInvalidHistorySignature", err)
	}
	if records, err := localStore.Load(ctx,"root:wrong-history-key"); err != nil || len(records) != 0 {
		t.Fatalf("invalid history was persisted: records=%d err=%v",len(records),err)
	}
}

func TestConcurrentHistorySynchronizersCannotInterleaveJournalPrefixes(t *testing.T) {
	ctx := context.Background()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	sourceStore, err := OpenFileStore(filepath.Join(t.TempDir(), "source.jsonl"))
	if err != nil { t.Fatal(err) }
	defer sourceStore.Close()
	config := Config{
		Identity: Identity{RootCID:"root:concurrent-history", NodeID:"node:source", PeerID:"peer:source"},
		Authority: NewAuthority("owner", map[string][]string{"worker":{"write"}}),
		Initial: map[string]string{"quantity":"10"},
		Authenticator:&testAuthenticator{}, Persister:sourceStore, Replicator:&testReplicator{},
	}
	entity, err := NewEntity(config)
	if err != nil { t.Fatal(err) }
	for i, value := range []string{"11", "12"} {
		if _, err := entity.RequestTransition(ctx, validRequest("concurrent-sync-"+value, uint64(i), setValue("quantity",value))); err != nil {
			t.Fatal(err)
		}
	}
	receiver, err := NewHTTPRecordReceiver(HTTPRecordReceiverConfig{
		Store:sourceStore, TrustedNodeKeys:map[NodeID]ed25519.PublicKey{"node:source":publicKey},
		NodeID:"node:source", PrivateKey:privateKey,
	})
	if err != nil { t.Fatal(err) }
	server := httptest.NewServer(receiver)
	defer server.Close()
	targetStore, err := OpenFileStore(filepath.Join(t.TempDir(), "target.jsonl"))
	if err != nil { t.Fatal(err) }
	defer targetStore.Close()

	const contenders = 12
	var wg sync.WaitGroup
	var appended atomic.Int32
	errorsFound := make(chan error, contenders)
	for i:=0; i<contenders; i++ {
		synchronizer, err := NewHTTPHistorySynchronizer(HTTPHistorySynchronizerConfig{
			Endpoint:server.URL+ReplicationHistoryHTTPPath, SourceNodeID:"node:source",
			SourcePublicKey:publicKey, Store:targetStore, AllowInsecureHTTP:true,
		})
		if err != nil { t.Fatal(err) }
		wg.Add(1)
		go func(syncer *HTTPHistorySynchronizer) {
			defer wg.Done()
			count, err := syncer.Sync(ctx,"root:concurrent-history")
			if err != nil { errorsFound <- err; return }
			appended.Add(int32(count))
		}(synchronizer)
	}
	wg.Wait()
	close(errorsFound)
	for err := range errorsFound { t.Errorf("concurrent history sync: %v",err) }
	if got:=appended.Load(); got!=3 {
		t.Fatalf("total records reported appended=%d, want exactly 3 despite concurrent syncs",got)
	}
	history, err := targetStore.Load(ctx,"root:concurrent-history")
	if err != nil { t.Fatal(err) }
	if len(history)!=3 { t.Fatalf("target history length=%d, want 3",len(history)) }
	if err:=validateReplicationHistory(ctx,history,nil); err!=nil {
		t.Fatalf("concurrently synchronized history is invalid: %v",err)
	}
}

func TestAtomicHistoryAppendRejectsConcurrentFork(t *testing.T) {
	ctx := context.Background()
	makeHistory := func(value string) []Record {
		store, err := OpenFileStore(filepath.Join(t.TempDir(), value+".jsonl"))
		if err != nil { t.Fatal(err) }
		defer store.Close()
		config := Config{
			Identity:Identity{RootCID:"root:atomic-fork",NodeID:"node:source",PeerID:PeerID("peer:"+value)},
			Authority:NewAuthority("owner",map[string][]string{"worker":{"write"}}),
			Initial:map[string]string{"value":value},Authenticator:&testAuthenticator{},
			Persister:store,Replicator:&testReplicator{},
		}
		if _, err := NewEntity(config); err != nil { t.Fatal(err) }
		records, err := store.Load(ctx,"root:atomic-fork")
		if err != nil { t.Fatal(err) }
		return records
	}
	left := makeHistory("left")
	right := makeHistory("right")
	if recordsEqual(left[0],right[0]) { t.Fatal("test setup did not create divergent genesis records") }
	target, err := OpenFileStore(filepath.Join(t.TempDir(),"target.jsonl"))
	if err != nil { t.Fatal(err) }
	defer target.Close()

	type result struct { count int; err error }
	results := make(chan result,2)
	var wg sync.WaitGroup
	for _, history := range [][]Record{left,right} {
		history := history
		wg.Add(1)
		go func() {
			defer wg.Done()
			count, err := target.AppendVerifiedHistory(ctx,"root:atomic-fork",history)
			results <- result{count:count,err:err}
		}()
	}
	wg.Wait()
	close(results)
	successes, divergences := 0,0
	for result := range results {
		if result.err==nil && result.count==1 { successes++; continue }
		if errors.Is(result.err,ErrHistoryDivergence) { divergences++; continue }
		t.Errorf("unexpected competing append result: count=%d err=%v",result.count,result.err)
	}
	if successes!=1 || divergences!=1 {
		t.Fatalf("successful histories=%d divergent histories=%d; want one of each",successes,divergences)
	}
	stored, err := target.Load(ctx,"root:atomic-fork")
	if err != nil { t.Fatal(err) }
	if len(stored)!=1 || (!recordsEqual(stored[0],left[0]) && !recordsEqual(stored[0],right[0])) {
		t.Fatalf("target journal contains neither complete winning prefix: %#v",stored)
	}
}
