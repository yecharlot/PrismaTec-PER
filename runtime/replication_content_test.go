package per

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestHTTPReplicationTransfersManifestAndBlocksBeforeEntityRecord(t *testing.T) {
	ctx := context.Background()
	const root RootCID = "root:http-content-transfer"
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }

	sourceJournal, err := OpenFileStore(filepath.Join(t.TempDir(), "source.journal"))
	if err != nil { t.Fatal(err) }
	defer sourceJournal.Close()
	sourceContent, err := OpenFileContentStore(filepath.Join(t.TempDir(), "source-content"))
	if err != nil { t.Fatal(err) }
	targetJournal, err := OpenFileStore(filepath.Join(t.TempDir(), "target.journal"))
	if err != nil { t.Fatal(err) }
	defer targetJournal.Close()
	targetContent, err := OpenFileContentStore(filepath.Join(t.TempDir(), "target-content"))
	if err != nil { t.Fatal(err) }

	receiver, err := NewHTTPRecordReceiver(HTTPRecordReceiverConfig{
		Store:targetJournal,
		TrustedNodeKeys:map[NodeID]ed25519.PublicKey{"node:content-source":publicKey},
		ContentStore:targetContent,
	})
	if err != nil { t.Fatal(err) }
	server := httptest.NewServer(receiver)
	defer server.Close()
	replicator, err := NewHTTPReplicator(HTTPReplicatorConfig{
		Endpoint:server.URL+ReplicationHTTPPath, SignerNodeID:"node:content-source",
		PrivateKey:privateKey, AllowInsecureHTTP:true, ContentStore:sourceContent,
	})
	if err != nil { t.Fatal(err) }

	authority := NewAuthority("owner",map[string][]string{"worker":{"write"}})
	config := Config{
		Identity:Identity{RootCID:root,NodeID:"node:content-source",PeerID:"peer:source"},
		Authority:authority,Initial:map[string]string{"status":"created"},
		Authenticator:&testAuthenticator{},Persister:sourceJournal,Replicator:replicator,ContentStore:sourceContent,
	}
	entity, err := NewEntity(config)
	if err != nil { t.Fatal(err) }
	entry, err := StoreContentEntry(ctx,sourceContent,"documents/state.txt","text/plain",[]byte("versioned remote content"))
	if err != nil { t.Fatal(err) }
	manifest, err := NewContentManifest(root,1,[]ContentEntry{entry})
	if err != nil { t.Fatal(err) }
	_, err = entity.RequestTransition(ctx,TransitionRequest{
		ID:"content-remote-v1",ActorID:"worker",Capability:"write",ExpectedVersion:0,
		Operation:ContentManifestTransition{Manifest:manifest,Operation:setValue("status","ready")},
	})
	if err != nil { t.Fatalf("commit and replicate content transition: %v",err) }

	records, err := targetJournal.Load(ctx,root)
	if err != nil || len(records)!=2 { t.Fatalf("target records=%d err=%v, want genesis + content transition",len(records),err) }
	targetManifest, err := loadVerifiedContentManifest(ctx,targetContent,root,1,records[1].Evidence.ContentManifestCID)
	if err != nil { t.Fatalf("target manifest verification: %v",err) }
	if len(targetManifest.Entries)!=1 { t.Fatalf("target manifest entries=%d, want 1",len(targetManifest.Entries)) }
	block, err := targetContent.Get(ctx,targetManifest.Entries[0].CID)
	if err != nil || !bytes.Equal(block,[]byte("versioned remote content")) { t.Fatalf("target block=%q err=%v",block,err) }

	recoveryConfig := config
	recoveryConfig.Identity.PeerID = "peer:destination-process"
	recoveryConfig.Persister = targetJournal
	recoveryConfig.Replicator = &testReplicator{}
	recoveryConfig.ContentStore = targetContent
	recovered, err := RecoverEntity(ctx,recoveryConfig,targetJournal)
	if err != nil { t.Fatalf("recover replicated entity with content: %v",err) }
	if recovered.Snapshot().ContentManifestCID != records[1].Evidence.ContentManifestCID { t.Fatal("recovered entity lost replicated manifest CID") }
}

func TestHTTPHistorySynchronizerFetchesVersionedContentBeforeAppendingHistory(t *testing.T) {
	ctx := context.Background()
	const root RootCID = "root:http-history-content"
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	sourceJournal, err := OpenFileStore(filepath.Join(t.TempDir(),"source.journal"))
	if err != nil { t.Fatal(err) }
	defer sourceJournal.Close()
	sourceContent, err := OpenFileContentStore(filepath.Join(t.TempDir(),"source-content"))
	if err != nil { t.Fatal(err) }
	authority := NewAuthority("owner",map[string][]string{"worker":{"write"}})
	entity, err := NewEntity(Config{
		Identity:Identity{RootCID:root,NodeID:"node:history-source",PeerID:"peer:history-source"},
		Authority:authority,Authenticator:&testAuthenticator{},Persister:sourceJournal,
		Replicator:&testReplicator{},ContentStore:sourceContent,
	})
	if err != nil { t.Fatal(err) }
	entry, err := StoreContentEntry(ctx,sourceContent,"modules/logic.lisp","text/plain",[]byte("(propose-set \"ready\" \"yes\")"))
	if err != nil { t.Fatal(err) }
	manifest, err := NewContentManifest(root,1,[]ContentEntry{entry})
	if err != nil { t.Fatal(err) }
	if _, err := entity.RequestTransition(ctx,TransitionRequest{ID:"history-content-v1",ActorID:"worker",Capability:"write",ExpectedVersion:0,Operation:ContentManifestTransition{Manifest:manifest}}); err != nil { t.Fatal(err) }

	sourceReceiver, err := NewHTTPRecordReceiver(HTTPRecordReceiverConfig{
		Store:sourceJournal,TrustedNodeKeys:map[NodeID]ed25519.PublicKey{"node:history-source":publicKey},
		NodeID:"node:history-source",PrivateKey:privateKey,ContentStore:sourceContent,
	})
	if err != nil { t.Fatal(err) }
	server := httptest.NewServer(sourceReceiver)
	defer server.Close()
	targetJournal, err := OpenFileStore(filepath.Join(t.TempDir(),"target.journal"))
	if err != nil { t.Fatal(err) }
	defer targetJournal.Close()
	targetContent, err := OpenFileContentStore(filepath.Join(t.TempDir(),"target-content"))
	if err != nil { t.Fatal(err) }
	synchronizer, err := NewHTTPHistorySynchronizer(HTTPHistorySynchronizerConfig{
		Endpoint:server.URL+ReplicationHistoryHTTPPath,SourceNodeID:"node:history-source",
		SourcePublicKey:publicKey,Store:targetJournal,ContentStore:targetContent,AllowInsecureHTTP:true,
	})
	if err != nil { t.Fatal(err) }
	added, err := synchronizer.Sync(ctx,root)
	if err != nil || added!=2 { t.Fatalf("history sync added=%d err=%v, want 2",added,err) }
	records, err := targetJournal.Load(ctx,root)
	if err != nil || len(records)!=2 { t.Fatalf("target history=%d err=%v",len(records),err) }
	manifest, err = loadVerifiedContentManifest(ctx,targetContent,root,1,records[1].Evidence.ContentManifestCID)
	if err != nil { t.Fatalf("synced manifest unavailable: %v",err) }
	block, err := targetContent.Get(ctx,manifest.Entries[0].CID)
	if err != nil || string(block)!="(propose-set \"ready\" \"yes\")" { t.Fatalf("synced content=%q err=%v",block,err) }
}

func TestHTTPContentReceiverRejectsInvalidSignatureAndUnreferencedBlocks(t *testing.T) {
	ctx := context.Background()
	const root RootCID = "root:http-content-reject"
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	_, attackerKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	sourceJournal, err := OpenFileStore(filepath.Join(t.TempDir(),"source.journal"))
	if err != nil { t.Fatal(err) }
	defer sourceJournal.Close()
	sourceContent, err := OpenFileContentStore(filepath.Join(t.TempDir(),"source-content"))
	if err != nil { t.Fatal(err) }
	targetJournal, err := OpenFileStore(filepath.Join(t.TempDir(),"target.journal"))
	if err != nil { t.Fatal(err) }
	defer targetJournal.Close()
	targetContent, err := OpenFileContentStore(filepath.Join(t.TempDir(),"target-content"))
	if err != nil { t.Fatal(err) }
	receiver, err := NewHTTPRecordReceiver(HTTPRecordReceiverConfig{
		Store:targetJournal,TrustedNodeKeys:map[NodeID]ed25519.PublicKey{"node:content-source":publicKey},ContentStore:targetContent,
	})
	if err != nil { t.Fatal(err) }
	server := httptest.NewServer(receiver)
	defer server.Close()
	replicator, err := NewHTTPReplicator(HTTPReplicatorConfig{
		Endpoint:server.URL+ReplicationHTTPPath,SignerNodeID:"node:content-source",PrivateKey:privateKey,
		AllowInsecureHTTP:true,ContentStore:sourceContent,
	})
	if err != nil { t.Fatal(err) }
	entity, err := NewEntity(Config{
		Identity:Identity{RootCID:root,NodeID:"node:content-source",PeerID:"peer:content-source"},
		Authority:NewAuthority("owner",nil),Authenticator:&testAuthenticator{},Persister:sourceJournal,
		Replicator:&testReplicator{},ContentStore:sourceContent,
	})
	if err != nil { t.Fatal(err) }
	genesis, err := sourceJournal.Load(ctx,root)
	if err != nil || len(genesis)!=1 { t.Fatalf("source genesis=%d err=%v",len(genesis),err) }
	if err := replicator.Replicate(ctx,genesis[0]); err != nil { t.Fatal(err) }

	unreferenced := []byte("not part of this manifest")
	unreferencedCID := ContentCID(rawSHA256CID(unreferenced))
	manifestCID := genesis[0].Evidence.ContentManifestCID
	send := func(key ed25519.PrivateKey, data []byte, cid ContentCID) int {
		payload := contentBlockPayload{Version:contentBlockProtocolVersion,SignerNodeID:"node:content-source",RootCID:root,EntityVersion:0,ManifestCID:manifestCID,CID:cid,Data:data}
		signingBytes, _ := payload.signingBytes()
		envelope := signedContentBlock{Version:payload.Version,SignerNodeID:payload.SignerNodeID,RootCID:payload.RootCID,EntityVersion:payload.EntityVersion,ManifestCID:payload.ManifestCID,CID:payload.CID,Data:payload.Data,Signature:ed25519.Sign(key,signingBytes)}
		body, _ := json.Marshal(envelope)
		endpoint, _ := contentBlockURL(server.URL+ReplicationHTTPPath,root,0,manifestCID,cid)
		response, requestErr := http.Post(endpoint,"application/json",bytes.NewReader(body))
		if requestErr != nil { t.Fatal(requestErr) }
		defer response.Body.Close()
		return response.StatusCode
	}
	if status := send(privateKey,unreferenced,unreferencedCID); status != http.StatusConflict {
		t.Fatalf("unreferenced content status=%d, want 409",status)
	}
	manifestBytes, err := sourceContent.Get(ctx,ContentCID(manifestCID))
	if err != nil { t.Fatal(err) }
	if status := send(attackerKey,manifestBytes,ContentCID(manifestCID)); status != http.StatusUnauthorized {
		t.Fatalf("invalid signature status=%d, want 401",status)
	}
	if _, err := targetContent.Get(ctx,unreferencedCID); !errors.Is(err,ErrInvalidContentManifest) {
		t.Fatalf("unreferenced block unexpectedly stored, get error=%v",err)
	}
}
