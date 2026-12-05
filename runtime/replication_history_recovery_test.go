package per

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

type failOnceHistoryStore struct {
	*FileStore
	failAt int
	calls int
}
func (s *failOnceHistoryStore) Persist(ctx context.Context, record Record) error {
	s.calls++
	if s.calls == s.failAt { return errors.New("simulated local disk interruption") }
	return s.FileStore.Persist(ctx, record)
}

// Override the promoted atomic appender so this fault-injection adapter can
// interrupt the second durable write and exercise the synchronizer's resume path.
func (s *failOnceHistoryStore) AppendVerifiedHistory(ctx context.Context, root RootCID, complete []Record) (int, error) {
	local, err := s.FileStore.Load(ctx, root)
	if err != nil { return 0, err }
	if len(local) > len(complete) { return 0, ErrHistoryDivergence }
	for i := range local {
		if !recordsEqual(local[i], complete[i]) { return 0, ErrHistoryDivergence }
	}
	appended := 0
	for _, record := range complete[len(local):] {
		if err := s.Persist(ctx, record); err != nil { return appended, err }
		appended++
	}
	return appended, nil
}

func TestHTTPHistorySynchronizationResumesAfterPartialLocalFailure(t *testing.T) {
	ctx := context.Background()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	sourceStore, err := OpenFileStore(filepath.Join(t.TempDir(), "source.jsonl"))
	if err != nil { t.Fatal(err) }
	defer sourceStore.Close()
	config := Config{
		Identity:Identity{RootCID:"root:history-resume",NodeID:"node:source",PeerID:"peer:source"},
		Authority:NewAuthority("owner",map[string][]string{"worker":{"write"}}),
		Initial:map[string]string{"value":"zero"},Authenticator:&testAuthenticator{},
		Persister:sourceStore,Replicator:&testReplicator{},
	}
	entity, err := NewEntity(config)
	if err != nil { t.Fatal(err) }
	if _, err := entity.RequestTransition(ctx,validRequest("resume-1",0,setValue("value","one"))); err != nil { t.Fatal(err) }
	if _, err := entity.RequestTransition(ctx,validRequest("resume-2",1,setValue("value","two"))); err != nil { t.Fatal(err) }
	receiver, err := NewHTTPRecordReceiver(HTTPRecordReceiverConfig{
		Store:sourceStore,TrustedNodeKeys:map[NodeID]ed25519.PublicKey{"node:source":publicKey},
		NodeID:"node:source",PrivateKey:privateKey,
	})
	if err != nil { t.Fatal(err) }
	server := httptest.NewServer(receiver)
	defer server.Close()

	targetStore, err := OpenFileStore(filepath.Join(t.TempDir(),"target.jsonl"))
	if err != nil { t.Fatal(err) }
	defer targetStore.Close()
	failing := &failOnceHistoryStore{FileStore:targetStore,failAt:2}
	firstSync, err := NewHTTPHistorySynchronizer(HTTPHistorySynchronizerConfig{
		Endpoint:server.URL+ReplicationHistoryHTTPPath,SourceNodeID:"node:source",
		SourcePublicKey:publicKey,Store:failing,AllowInsecureHTTP:true,
	})
	if err != nil { t.Fatal(err) }
	if appended, err := firstSync.Sync(ctx,"root:history-resume"); err == nil || appended != 1 {
		t.Fatalf("interrupted sync appended=%d err=%v; want one durable record and an error",appended,err)
	}
	local, err := targetStore.Load(ctx,"root:history-resume")
	if err != nil || len(local) != 1 { t.Fatalf("partial local prefix len=%d err=%v",len(local),err) }

	resumed, err := NewHTTPHistorySynchronizer(HTTPHistorySynchronizerConfig{
		Endpoint:server.URL+ReplicationHistoryHTTPPath,SourceNodeID:"node:source",
		SourcePublicKey:publicKey,Store:targetStore,AllowInsecureHTTP:true,
	})
	if err != nil { t.Fatal(err) }
	appended, err := resumed.Sync(ctx,"root:history-resume")
	if err != nil { t.Fatalf("resume synchronization: %v",err) }
	if appended != 2 { t.Fatalf("resume appended=%d, want remaining two records",appended) }
	local, err = targetStore.Load(ctx,"root:history-resume")
	if err != nil || len(local) != 3 { t.Fatalf("resumed local history len=%d err=%v",len(local),err) }
}
