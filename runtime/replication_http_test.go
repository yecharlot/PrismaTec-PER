package per

import (
 "context"
 "crypto/ed25519"
 "crypto/rand"
 "encoding/json"
 "errors"
 "net/http"
 "net/http/httptest"
 "path/filepath"
 "strings"
 "testing"
)

func newHTTPTestEntity(t *testing.T,path string)(*FileStore,[]Record) {
 t.Helper()
 store,err:=OpenFileStore(path); if err!=nil { t.Fatal(err) }
 entity,err:=NewEntity(Config{
  Identity:Identity{RootCID:"root:http-replication",NodeID:"node:source",PeerID:"peer:source"},
  Authority:NewAuthority("owner",map[string][]string{"worker":{"write"}}),
  Initial:map[string]string{"quantity":"10"},Authenticator:&testAuthenticator{},
  Persister:store,Replicator:&testReplicator{},
 })
 if err!=nil { t.Fatal(err) }
 if _,err:=entity.RequestTransition(context.Background(),validRequest("http-transition-1",0,setValue("quantity","12"))); err!=nil { t.Fatal(err) }
 if _,err:=entity.RequestTransition(context.Background(),validRequest("http-transition-2",1,setValue("quantity","14"))); err!=nil { t.Fatal(err) }
 records,err:=store.Load(context.Background(),"root:http-replication"); if err!=nil { t.Fatal(err) }
 return store,records
}
func newHTTPTestReplicator(t *testing.T,endpoint string,signer NodeID,key ed25519.PrivateKey)*HTTPReplicator {
 t.Helper()
 replicator,err:=NewHTTPReplicator(HTTPReplicatorConfig{Endpoint:endpoint,SignerNodeID:signer,PrivateKey:key,AllowInsecureHTTP:true})
 if err!=nil { t.Fatal(err) }
 return replicator
}

func TestHTTPReplicationBetweenIndependentJournals(t *testing.T) {
 source,records:=newHTTPTestEntity(t,filepath.Join(t.TempDir(),"source.jsonl")); defer source.Close()
 publicKey,privateKey,err:=ed25519.GenerateKey(rand.Reader); if err!=nil { t.Fatal(err) }
 target,err:=OpenFileStore(filepath.Join(t.TempDir(),"target.jsonl")); if err!=nil { t.Fatal(err) }; defer target.Close()
 receiver,err:=NewHTTPRecordReceiver(HTTPRecordReceiverConfig{Store:target,TrustedNodeKeys:map[NodeID]ed25519.PublicKey{"node:source":publicKey}})
 if err!=nil { t.Fatal(err) }
 server:=httptest.NewServer(receiver); defer server.Close()
 replicator:=newHTTPTestReplicator(t,server.URL+ReplicationHTTPPath,"node:source",privateKey)
 for _,record:=range records { if err:=replicator.Replicate(context.Background(),record); err!=nil { t.Fatalf("replicate %s: %v",record.Evidence.TransitionID,err) } }
 received,err:=target.Load(context.Background(),"root:http-replication")
 if err!=nil || len(received)!=len(records) { t.Fatalf("received=%d err=%v",len(received),err) }
 for i:=range records { if !recordsEqual(records[i],received[i]) { t.Fatalf("record %d differs across independent journals",i) } }
 if err:=replicator.Replicate(context.Background(),records[1]); err!=nil { t.Fatalf("idempotent replay: %v",err) }
 received,_=target.Load(context.Background(),"root:http-replication")
 if len(received)!=len(records) { t.Fatalf("duplicate append changed count to %d",len(received)) }
}

func TestHTTPReplicationRetriesAfterAcceptedResponseIsLost(t *testing.T) {
 source,records:=newHTTPTestEntity(t,filepath.Join(t.TempDir(),"source.jsonl")); defer source.Close()
 publicKey,privateKey,err:=ed25519.GenerateKey(rand.Reader); if err!=nil { t.Fatal(err) }
 target,err:=OpenFileStore(filepath.Join(t.TempDir(),"target.jsonl")); if err!=nil { t.Fatal(err) }; defer target.Close()
 receiver,err:=NewHTTPRecordReceiver(HTTPRecordReceiverConfig{Store:target,TrustedNodeKeys:map[NodeID]ed25519.PublicKey{"node:source":publicKey}})
 if err!=nil { t.Fatal(err) }
 calls:=0
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request) {
  calls++
  if calls==1 {
   recorder:=httptest.NewRecorder()
   receiver.ServeHTTP(recorder,r)
   hijacker,ok:=w.(http.Hijacker); if !ok { t.Error("hijacking unavailable"); return }
   conn,_,err:=hijacker.Hijack(); if err!=nil { t.Error(err); return }; _=conn.Close(); return
  }
  receiver.ServeHTTP(w,r)
 }))
 defer server.Close()
 replicator:=newHTTPTestReplicator(t,server.URL+ReplicationHTTPPath,"node:source",privateKey)
 if err:=replicator.Replicate(context.Background(),records[0]); err==nil { t.Fatal("expected transport error after receiver committed genesis") }
 if err:=replicator.Replicate(context.Background(),records[0]); err!=nil { t.Fatalf("idempotent retry: %v",err) }
 received,err:=target.Load(context.Background(),"root:http-replication")
 if err!=nil || len(received)!=1 { t.Fatalf("receiver history=%d err=%v; want one genesis",len(received),err) }
}

func TestHTTPReceiverRejectsInvalidSignature(t *testing.T) {
 source,records:=newHTTPTestEntity(t,filepath.Join(t.TempDir(),"source.jsonl")); defer source.Close()
 trusted,_,err:=ed25519.GenerateKey(rand.Reader); if err!=nil { t.Fatal(err) }
 _,attacker,err:=ed25519.GenerateKey(rand.Reader); if err!=nil { t.Fatal(err) }
 target,err:=OpenFileStore(filepath.Join(t.TempDir(),"target.jsonl")); if err!=nil { t.Fatal(err) }; defer target.Close()
 receiver,err:=NewHTTPRecordReceiver(HTTPRecordReceiverConfig{Store:target,TrustedNodeKeys:map[NodeID]ed25519.PublicKey{"node:source":trusted}})
 if err!=nil { t.Fatal(err) }
 server:=httptest.NewServer(receiver); defer server.Close()
 canonical,_:=json.Marshal(replicationSigningPayload{Version:replicationProtocolVersion,SignerNodeID:"node:source",Record:records[0]})
 envelope:=signedRecord{Version:replicationProtocolVersion,SignerNodeID:"node:source",Record:records[0],Signature:ed25519.Sign(attacker,canonical)}
 body,_:=json.Marshal(envelope)
 response,err:=http.Post(server.URL+ReplicationHTTPPath,"application/json",strings.NewReader(string(body)))
 if err!=nil { t.Fatal(err) }; response.Body.Close()
 if response.StatusCode!=http.StatusUnauthorized { t.Fatalf("status=%d, want 401",response.StatusCode) }
 received,_:=target.Load(context.Background(),"root:http-replication")
 if len(received)!=0 { t.Fatal("invalidly signed record was persisted") }
}

func TestHTTPReceiverRejectsOutOfOrderThenAcceptsOrderedRetry(t *testing.T) {
 source,records:=newHTTPTestEntity(t,filepath.Join(t.TempDir(),"source.jsonl")); defer source.Close()
 publicKey,privateKey,err:=ed25519.GenerateKey(rand.Reader); if err!=nil { t.Fatal(err) }
 target,err:=OpenFileStore(filepath.Join(t.TempDir(),"target.jsonl")); if err!=nil { t.Fatal(err) }; defer target.Close()
 receiver,err:=NewHTTPRecordReceiver(HTTPRecordReceiverConfig{Store:target,TrustedNodeKeys:map[NodeID]ed25519.PublicKey{"node:source":publicKey}})
 if err!=nil { t.Fatal(err) }
 server:=httptest.NewServer(receiver); defer server.Close()
 replicator:=newHTTPTestReplicator(t,server.URL+ReplicationHTTPPath,"node:source",privateKey)
 if err:=replicator.Replicate(context.Background(),records[2]); err==nil { t.Fatal("out-of-order record accepted") }
 for _,record:=range records { if err:=replicator.Replicate(context.Background(),record); err!=nil { t.Fatalf("ordered delivery %s: %v",record.Evidence.TransitionID,err) } }
 received,_:=target.Load(context.Background(),"root:http-replication")
 if len(received)!=3 { t.Fatalf("receiver history=%d, want 3",len(received)) }
}

func TestHTTPReplicatorRequiresHTTPSUnlessExplicitlyAllowed(t *testing.T) {
 _,privateKey,err:=ed25519.GenerateKey(rand.Reader); if err!=nil { t.Fatal(err) }
 _,err=NewHTTPReplicator(HTTPReplicatorConfig{Endpoint:"http://example.test"+ReplicationHTTPPath,SignerNodeID:"node:a",PrivateKey:privateKey})
 if !errors.Is(err,ErrInvalidConfig) { t.Fatalf("config error=%v, want ErrInvalidConfig",err) }
}

func TestHTTPReplicatorRejectsRedirects(t *testing.T) {
 _,privateKey,err:=ed25519.GenerateKey(rand.Reader); if err!=nil { t.Fatal(err) }
 redirect:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request) {
  http.Redirect(w,r,"http://127.0.0.1:1/redirect-target",http.StatusTemporaryRedirect)
 }))
 defer redirect.Close()
 replicator:=newHTTPTestReplicator(t,redirect.URL+ReplicationHTTPPath,"node:a",privateKey)
 err=replicator.Replicate(context.Background(),Record{Identity:Identity{RootCID:"root:x"},Evidence:Evidence{TransitionID:"t1",Hash:"h"}})
 if err==nil || !strings.Contains(err.Error(),"307") { t.Fatalf("redirect error=%v, want HTTP 307 rejection",err) }
}

func TestHTTPReplicationWithDurableOutboxAcrossSourceRestart(t *testing.T) {
 publicKey,privateKey,err:=ed25519.GenerateKey(rand.Reader)
 if err!=nil { t.Fatal(err) }
 target,err:=OpenFileStore(filepath.Join(t.TempDir(),"target.journal"))
 if err!=nil { t.Fatal(err) }
 defer target.Close()
 receiver,err:=NewHTTPRecordReceiver(HTTPRecordReceiverConfig{
  Store:target,TrustedNodeKeys:map[NodeID]ed25519.PublicKey{"node:source":publicKey},
 })
 if err!=nil { t.Fatal(err) }
 server:=httptest.NewServer(receiver)
 defer server.Close()

 sourcePath:=filepath.Join(t.TempDir(),"source.journal")
 outboxPath:=filepath.Join(t.TempDir(),"source.outbox")
 source,err:=OpenFileStore(sourcePath)
 if err!=nil { t.Fatal(err) }
 outbox,err:=OpenFileOutbox(outboxPath)
 if err!=nil { t.Fatal(err) }
 remote:=newHTTPTestReplicator(t,server.URL+ReplicationHTTPPath,"node:source",privateKey)
 durableRemote,err:=NewFileOutboxReplicator(outbox,remote)
 if err!=nil { t.Fatal(err) }
 config:=Config{
  Identity:Identity{RootCID:"root:http-outbox",NodeID:"node:source",PeerID:"peer:source-process-a"},
  Authority:NewAuthority("owner",map[string][]string{"worker":{"write"}}),
  Initial:map[string]string{"quantity":"3"},Authenticator:&testAuthenticator{},
  Persister:source,Replicator:durableRemote,
 }
 entity,err:=NewEntity(config)
 if err!=nil { t.Fatal(err) }
 if _,err:=entity.RequestTransition(context.Background(),validRequest("remote-1",0,setValue("quantity","4"))); err!=nil { t.Fatal(err) }
 if err:=outbox.Close(); err!=nil { t.Fatal(err) }
 if err:=source.Close(); err!=nil { t.Fatal(err) }

 // Restart the source process with new in-memory objects and a different PeerID.
 sourceB,err:=OpenFileStore(sourcePath)
 if err!=nil { t.Fatal(err) }
 defer sourceB.Close()
 outboxB,err:=OpenFileOutbox(outboxPath)
 if err!=nil { t.Fatal(err) }
 defer outboxB.Close()
 remoteB:=newHTTPTestReplicator(t,server.URL+ReplicationHTTPPath,"node:source",privateKey)
 durableRemoteB,err:=NewFileOutboxReplicator(outboxB,remoteB)
 if err!=nil { t.Fatal(err) }
 config.Identity.PeerID="peer:source-process-b"
 config.Persister=sourceB
 config.Replicator=durableRemoteB
 recovered,err:=RecoverEntity(context.Background(),config,sourceB)
 if err!=nil { t.Fatalf("recover source after restart: %v",err) }
 if recovered.Snapshot().Version!=1 { t.Fatalf("recovered source version=%d, want 1",recovered.Snapshot().Version) }
 if _,err:=recovered.RequestTransition(context.Background(),validRequest("remote-2",1,setValue("quantity","5"))); err!=nil { t.Fatal(err) }
 received,err:=target.Load(context.Background(),"root:http-outbox")
 if err!=nil || len(received)!=3 { t.Fatalf("remote journal records=%d err=%v, want genesis + two transitions",len(received),err) }
}

func TestHTTPReplicationUsesTLSWithVerifiedTestCertificate(t *testing.T) {
 source,records:=newHTTPTestEntity(t,filepath.Join(t.TempDir(),"source.journal"))
 defer source.Close()
 publicKey,privateKey,err:=ed25519.GenerateKey(rand.Reader)
 if err!=nil { t.Fatal(err) }
 target,err:=OpenFileStore(filepath.Join(t.TempDir(),"target.journal"))
 if err!=nil { t.Fatal(err) }
 defer target.Close()
 receiver,err:=NewHTTPRecordReceiver(HTTPRecordReceiverConfig{
  Store:target,TrustedNodeKeys:map[NodeID]ed25519.PublicKey{"node:source":publicKey},
 })
 if err!=nil { t.Fatal(err) }
 server:=httptest.NewTLSServer(receiver)
 defer server.Close()
 replicator,err:=NewHTTPReplicator(HTTPReplicatorConfig{
  Endpoint:server.URL+ReplicationHTTPPath,SignerNodeID:"node:source",
  PrivateKey:privateKey,Client:server.Client(),
 })
 if err!=nil { t.Fatal(err) }
 if err:=replicator.Replicate(context.Background(),records[0]); err!=nil { t.Fatalf("TLS replication: %v",err) }
 received,err:=target.Load(context.Background(),"root:http-replication")
 if err!=nil || len(received)!=1 { t.Fatalf("TLS receiver records=%d err=%v",len(received),err) }
}
