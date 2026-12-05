package per

import (
 "bytes"
 "context"
 "crypto/ed25519"
 "encoding/json"
 "encoding/hex"
 "errors"
 "fmt"
 "io"
 "mime"
 "net/http"
 "net/url"
 "strings"
 "sync"
 "strings"
 "time"
)

const ReplicationHTTPPath = "/v1/records"
const replicationProtocolVersion = 1
const maxReplicationBody = 16 << 20

type signedRecord struct {
 Version int `json:"version"`
 SignerNodeID NodeID `json:"signer_node_id"`
 Record Record `json:"record"`
 Signature []byte `json:"signature"`
}
type replicationSigningPayload struct {
 Version int `json:"version"`
 SignerNodeID NodeID `json:"signer_node_id"`
 Record Record `json:"record"`
}

type HTTPReplicatorConfig struct {
 Endpoint string
 SignerNodeID NodeID
 PrivateKey ed25519.PrivateKey
 Client *http.Client
 AllowInsecureHTTP bool
 ContentStore ContentBlockStore
}
type HTTPReplicator struct {
 endpoint string
 signer NodeID
 privateKey ed25519.PrivateKey
 client *http.Client
 contentStore ContentBlockStore
}

func NewHTTPReplicator(config HTTPReplicatorConfig) (*HTTPReplicator, error) {
 parsed, err := url.Parse(config.Endpoint)
 if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" || parsed.RawQuery != "" {
  return nil, fmt.Errorf("%w: invalid replication endpoint", ErrInvalidConfig)
 }
 if parsed.Scheme != "https" && !(config.AllowInsecureHTTP && parsed.Scheme == "http") {
  return nil, fmt.Errorf("%w: replication endpoint must use HTTPS", ErrInvalidConfig)
 }
 if parsed.Path != ReplicationHTTPPath || config.SignerNodeID == "" || len(config.PrivateKey) != ed25519.PrivateKeySize {
  return nil, ErrInvalidConfig
 }
 client := &http.Client{Timeout:10*time.Second,CheckRedirect:func(*http.Request,[]*http.Request) error { return http.ErrUseLastResponse }}
 if config.Client != nil {
  copied := *config.Client
  copied.CheckRedirect = func(*http.Request,[]*http.Request) error { return http.ErrUseLastResponse }
  client = &copied
 }
 return &HTTPReplicator{endpoint:config.Endpoint, signer:config.SignerNodeID,
  privateKey:append(ed25519.PrivateKey(nil),config.PrivateKey...), client:client, contentStore:config.ContentStore}, nil
}

func (r *HTTPReplicator) Replicate(ctx context.Context, record Record) error {
 if record.Identity.RootCID == "" || record.Evidence.TransitionID == "" || record.Evidence.Hash == "" { return ErrInvalidProposal }
 if err := r.replicateContentForRecord(ctx, record); err != nil { return fmt.Errorf("per: replicate referenced content: %w", err) }
 payload := replicationSigningPayload{Version:replicationProtocolVersion,SignerNodeID:r.signer,Record:record}
 canonical, err := json.Marshal(payload)
 if err != nil { return fmt.Errorf("per: encode replication payload: %w",err) }
 envelope := signedRecord{Version:replicationProtocolVersion,SignerNodeID:r.signer,Record:record,
  Signature:ed25519.Sign(r.privateKey,canonical)}
 body, err := json.Marshal(envelope)
 if err != nil { return fmt.Errorf("per: encode signed replication record: %w",err) }
 request, err := http.NewRequestWithContext(ctx,http.MethodPost,r.endpoint,bytes.NewReader(body))
 if err != nil { return fmt.Errorf("per: create replication request: %w",err) }
 request.Header.Set("Content-Type","application/json")
 response, err := r.client.Do(request)
 if err != nil { return fmt.Errorf("per: send replication record: %w",err) }
 defer response.Body.Close()
 _, _ = io.Copy(io.Discard,io.LimitReader(response.Body,4096))
 if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusCreated {
  return fmt.Errorf("per: replication receiver returned HTTP %d",response.StatusCode)
 }
 return nil
}

type ReplicationJournal interface { Persister; RecordReader }
type HTTPRecordReceiverConfig struct {
 Store ReplicationJournal
 TrustedNodeKeys map[NodeID]ed25519.PublicKey
 CustodyProtocol CustodyProtocol
 NodeID NodeID
 PrivateKey ed25519.PrivateKey
 Reservations CustodyReservationStore
 ContentStore ContentBlockStore
}
type HTTPRecordReceiver struct {
 store ReplicationJournal
 trusted map[NodeID]ed25519.PublicKey
 custody CustodyProtocol
 nodeID NodeID
 privateKey ed25519.PrivateKey
 reservations CustodyReservationStore
 contentStore ContentBlockStore
 mu sync.Mutex
}

func NewHTTPRecordReceiver(config HTTPRecordReceiverConfig) (*HTTPRecordReceiver,error) {
 if config.Store == nil || len(config.TrustedNodeKeys)==0 { return nil,ErrInvalidConfig }
 trusted:=make(map[NodeID]ed25519.PublicKey,len(config.TrustedNodeKeys))
 for node,key:=range config.TrustedNodeKeys {
  if node=="" || len(key)!=ed25519.PublicKeySize { return nil,ErrInvalidConfig }
  trusted[node]=append(ed25519.PublicKey(nil),key...)
 }
 if (config.NodeID=="") != (len(config.PrivateKey)==0) || (config.NodeID!="" && len(config.PrivateKey)!=ed25519.PrivateKeySize) { return nil,ErrInvalidConfig }
 if config.Reservations!=nil && config.NodeID=="" { return nil,ErrInvalidConfig }
 if config.NodeID!="" {
  localKey,ok:=trusted[config.NodeID]
  if !ok || !bytes.Equal(localKey,config.PrivateKey.Public().(ed25519.PublicKey)) { return nil,ErrInvalidConfig }
 }
 return &HTTPRecordReceiver{store:config.Store,trusted:trusted,custody:config.CustodyProtocol,
  nodeID:config.NodeID,privateKey:append(ed25519.PrivateKey(nil),config.PrivateKey...),reservations:config.Reservations,contentStore:config.ContentStore},nil
}

func (receiver *HTTPRecordReceiver) ServeHTTP(w http.ResponseWriter,r *http.Request) {
 if strings.HasPrefix(r.URL.Path, ContentHTTPPathPrefix) { receiver.serveContentBlock(w,r); return }
 if r.URL.Path==CustodyAcceptanceHTTPPath { receiver.serveCustodyAcceptance(w,r); return }
 if r.URL.Path==ReplicationHistoryHTTPPath { receiver.serveHistory(w,r); return }
 if r.URL.Path!=ReplicationHTTPPath { http.NotFound(w,r); return }
 if r.Method!=http.MethodPost { w.Header().Set("Allow",http.MethodPost); http.Error(w,"method not allowed",http.StatusMethodNotAllowed); return }
 mediaType,_,mediaErr:=mime.ParseMediaType(r.Header.Get("Content-Type"))
 if mediaErr!=nil || mediaType!="application/json" { http.Error(w,"application/json required",http.StatusUnsupportedMediaType); return }
 r.Body=http.MaxBytesReader(w,r.Body,maxReplicationBody)
 decoder:=json.NewDecoder(r.Body)
 decoder.DisallowUnknownFields()
 var envelope signedRecord
 if err:=decoder.Decode(&envelope); err!=nil { http.Error(w,"invalid replication envelope",http.StatusBadRequest); return }
 var trailing any
 if err:=decoder.Decode(&trailing); !errors.Is(err,io.EOF) { http.Error(w,"multiple JSON values are not accepted",http.StatusBadRequest); return }
 if envelope.Version!=replicationProtocolVersion || envelope.SignerNodeID=="" { http.Error(w,"unsupported replication envelope",http.StatusBadRequest); return }
 publicKey,ok:=receiver.trusted[envelope.SignerNodeID]
 if !ok { http.Error(w,"untrusted signer",http.StatusUnauthorized); return }
 canonical,err:=json.Marshal(replicationSigningPayload{Version:envelope.Version,SignerNodeID:envelope.SignerNodeID,Record:envelope.Record})
 if err!=nil || len(envelope.Signature)!=ed25519.SignatureSize || !ed25519.Verify(publicKey,canonical,envelope.Signature) {
  http.Error(w,"invalid node signature",http.StatusUnauthorized); return
 }
 receiver.mu.Lock()
 defer receiver.mu.Unlock()
 record:=envelope.Record
 if record.Identity.RootCID=="" || record.Evidence.RootCID!=record.Identity.RootCID ||
  record.Evidence.TransitionID=="" || record.Evidence.Hash=="" {
  http.Error(w,"invalid record identity",http.StatusBadRequest); return
 }
 history,err:=receiver.store.Load(r.Context(),record.Identity.RootCID)
 if err!=nil { http.Error(w,"receiver journal unavailable",http.StatusInternalServerError); return }
 if len(history)>0 {
  if err:=validateReplicationHistory(r.Context(),history,receiver.custody); err!=nil {
   http.Error(w,"stored receiver history is invalid",http.StatusInternalServerError); return
  }
 }
 if err:=receiver.ensureRecordContent(r.Context(),record); err!=nil {
  status:=http.StatusUnprocessableEntity
  if errors.Is(err,ErrContentStoreRequired) { status=http.StatusServiceUnavailable }
  http.Error(w,err.Error(),status); return
 }
 for _,existing:=range history {
  if existing.Evidence.TransitionID==record.Evidence.TransitionID {
   if recordsEqual(existing,record) {
    if acceptance:=record.Evidence.Custody; acceptance!=nil && receiver.reservations!=nil {
     if err:=receiver.reservations.Complete(r.Context(),acceptance.Offer); err!=nil {
      http.Error(w,"cannot complete durable custody reservation",http.StatusInternalServerError); return
     }
    }
    w.WriteHeader(http.StatusOK); return
   }
   http.Error(w,"transition ID conflicts with stored record",http.StatusConflict); return
  }
 }
 if acceptance:=record.Evidence.Custody; acceptance!=nil {
  if receiver.reservations==nil || receiver.nodeID=="" || acceptance.Offer.ToNodeID!=receiver.nodeID {
   http.Error(w,"destination custody reservation is not configured",http.StatusUnprocessableEntity); return
  }
  if err:=receiver.reservations.Verify(r.Context(),acceptance.Offer); err!=nil {
   http.Error(w,"custody offer was not durably reserved by this destination",http.StatusConflict); return
  }
 }
 if err:=validateReplicationAppend(r.Context(),history,record,envelope.SignerNodeID,receiver.custody); err!=nil {
  status:=http.StatusConflict
  if errors.Is(err,ErrInvalidJournal)||errors.Is(err,ErrInvalidCustodyAcceptance)||errors.Is(err,ErrAuthorityMismatch)||errors.Is(err,ErrInvalidAuthorityMutation) { status=http.StatusUnprocessableEntity }
  if errors.Is(err,ErrUnauthorized) { status=http.StatusUnauthorized }
  http.Error(w,err.Error(),status); return
 }
 if err:=receiver.store.Persist(r.Context(),record); err!=nil {
  if errors.Is(err,ErrJournalConflict) { http.Error(w,"transition ID conflict",http.StatusConflict); return }
  http.Error(w,"receiver journal persistence failed",http.StatusInternalServerError); return
 }
 if acceptance:=record.Evidence.Custody; acceptance!=nil {
  if err:=receiver.reservations.Complete(r.Context(),acceptance.Offer); err!=nil {
   http.Error(w,"record persisted but custody reservation completion failed",http.StatusInternalServerError); return
  }
 }
 w.WriteHeader(http.StatusCreated)
}

func recordsEqual(a,b Record) bool {
 left,e1:=json.Marshal(a); right,e2:=json.Marshal(b)
 return e1==nil && e2==nil && bytes.Equal(left,right)
}

func validateReplicationAppend(ctx context.Context,history []Record,incoming Record,signer NodeID,custody CustodyProtocol) error {
 if len(history)==0 {
  if !incoming.Genesis || signer!=incoming.Identity.NodeID { return fmt.Errorf("%w: first record must be signed genesis",ErrInvalidJournal) }
  if err:=verifyRecord(incoming,"",0,true); err!=nil { return err }
  authority,err:=authorityFromSnapshot(incoming.Authority); if err!=nil { return err }
  digest,err:=authority.digest(); if err!=nil || digest!=incoming.AuthorityHash { return ErrAuthorityMismatch }
  if incoming.Evidence.ActorID!=authority.OwnerID || incoming.Evidence.Capability!="entity.genesis" { return ErrInvalidJournal }
  return nil
 }
 if incoming.Genesis { return fmt.Errorf("%w: genesis already exists",ErrInvalidJournal) }
 if err:=validateReplicationHistory(ctx,history,custody); err!=nil { return err }
 return validateReplicationStep(ctx,history[len(history)-1],incoming,signer,custody)
}

func validateReplicationStep(ctx context.Context,previous,incoming Record,signer NodeID,custody CustodyProtocol) error {
 if signer!=previous.Identity.NodeID { return fmt.Errorf("%w: signer is not current custodian",ErrUnauthorized) }
 if incoming.Identity.RootCID!=previous.Identity.RootCID { return ErrIdentityMismatch }
 if err:=verifyRecord(incoming,previous.Evidence.Hash,previous.Snapshot.Version,false); err!=nil { return err }
 previousAuthority,err:=authorityFromSnapshot(previous.Authority); if err!=nil { return err }
 nextAuthority,err:=authorityFromSnapshot(incoming.Authority); if err!=nil { return err }
 nextDigest,err:=nextAuthority.digest(); if err!=nil || nextDigest!=incoming.AuthorityHash { return ErrAuthorityMismatch }
 if !validAuthorityEvolution(previousAuthority,nextAuthority,incoming.Evidence) { return ErrInvalidAuthorityMutation }
 if acceptance:=incoming.Evidence.Custody; acceptance!=nil {
  offer:=acceptance.Offer
  stateDigest,stateErr:=stateHash(previous.Snapshot)
  authorityDigest,authorityErr:=previousAuthority.digest()
  if stateErr!=nil || authorityErr!=nil || offer.RootCID!=previous.Identity.RootCID ||
   offer.FromNodeID!=previous.Identity.NodeID || offer.ToNodeID=="" ||
   offer.ToNodeID==previous.Identity.NodeID || offer.ToNodeID!=incoming.Identity.NodeID ||
   offer.TransitionID!=incoming.Evidence.TransitionID || offer.ExpectedVersion!=previous.Snapshot.Version ||
   offer.PreviousEvidenceHash!=previous.Evidence.Hash || offer.StateHash!=stateDigest ||
   offer.AuthorityHash!=authorityDigest || incoming.Evidence.ActorID!=previousAuthority.OwnerID ||
   incoming.Evidence.Capability!=CustodyTransferCapability ||
   !previousAuthority.allows(incoming.Evidence.ActorID,CustodyTransferCapability) {
   return ErrInvalidCustodyAcceptance
  }
  if err:=validateAcceptance(ctx,custody,offer,*acceptance); err!=nil { return err }
 } else if incoming.Identity.NodeID!=previous.Identity.NodeID {
  return fmt.Errorf("%w: NodeID changed without custody acceptance",ErrInvalidJournal)
 } else if incoming.Evidence.Capability==AuthorityManageCapability {
  if incoming.Evidence.ActorID!=previousAuthority.OwnerID { return ErrUnauthorized }
 } else if !previousAuthority.allows(incoming.Evidence.ActorID,incoming.Evidence.Capability) {
  return ErrUnauthorized
 }
 return nil
}
func validateReplicationHistory(ctx context.Context,history []Record,custody CustodyProtocol) error {
 if len(history)==0 { return ErrInvalidJournal }
 first:=history[0]
 if !first.Genesis { return ErrInvalidJournal }
 if err:=verifyRecord(first,"",0,true); err!=nil { return err }
 firstAuthority,err:=authorityFromSnapshot(first.Authority); if err!=nil { return err }
 digest,err:=firstAuthority.digest(); if err!=nil || digest!=first.AuthorityHash { return ErrAuthorityMismatch }
 if first.Evidence.ActorID!=firstAuthority.OwnerID || first.Evidence.Capability!="entity.genesis" { return ErrInvalidJournal }
 for index:=1;index<len(history);index++ {
  if err:=validateReplicationStep(ctx,history[index-1],history[index],history[index-1].Identity.NodeID,custody); err!=nil { return err }
 }
 return nil
}


// serveCustodyAcceptance authenticates the current source custodian, verifies that this
// destination already has the exact history prefix, durably reserves the RootCID, and
// only then signs the offer. A reservation is fail-closed and cannot silently expire.
func (receiver *HTTPRecordReceiver) serveCustodyAcceptance(w http.ResponseWriter,r *http.Request) {
 if r.Method!=http.MethodPost { w.Header().Set("Allow",http.MethodPost); http.Error(w,"method not allowed",http.StatusMethodNotAllowed); return }
 if receiver.nodeID=="" || len(receiver.privateKey)!=ed25519.PrivateKeySize || receiver.reservations==nil {
  http.Error(w,"custody acceptance is not configured",http.StatusNotImplemented); return
 }
 mediaType,_,err:=mime.ParseMediaType(r.Header.Get("Content-Type"))
 if err!=nil || mediaType!="application/json" { http.Error(w,"application/json required",http.StatusUnsupportedMediaType); return }
 r.Body=http.MaxBytesReader(w,r.Body,64*1024)
 decoder:=json.NewDecoder(r.Body); decoder.DisallowUnknownFields()
 var request signedCustodyRequest
 if err:=decoder.Decode(&request); err!=nil { http.Error(w,"invalid custody request",http.StatusBadRequest); return }
 var trailing any
 if err:=decoder.Decode(&trailing); !errors.Is(err,io.EOF) { http.Error(w,"multiple JSON values are not accepted",http.StatusBadRequest); return }
 payload:=request.custodyRequestPayload
 challenge,challengeErr:=hex.DecodeString(payload.Offer.Challenge)
 if payload.Version!=custodyProtocolVersion || payload.SignerNodeID=="" || payload.Offer.FromNodeID!=payload.SignerNodeID ||
  payload.Offer.ToNodeID!=receiver.nodeID || payload.Offer.RootCID=="" || payload.Offer.TransitionID=="" ||
  payload.Offer.PreviousEvidenceHash=="" || payload.Offer.StateHash=="" || payload.Offer.AuthorityHash=="" ||
  challengeErr!=nil || len(challenge)!=32 {
  http.Error(w,"custody request identity mismatch",http.StatusBadRequest); return
 }
 publicKey,ok:=receiver.trusted[payload.SignerNodeID]
 canonical,marshalErr:=json.Marshal(payload)
 if !ok || marshalErr!=nil || len(request.Signature)!=ed25519.SignatureSize || !ed25519.Verify(publicKey,canonical,request.Signature) {
  http.Error(w,"invalid custody request signature",http.StatusUnauthorized); return
 }
 receiver.mu.Lock()
 defer receiver.mu.Unlock()
 history,err:=receiver.store.Load(r.Context(),payload.Offer.RootCID)
 if err!=nil { http.Error(w,"destination journal unavailable",http.StatusInternalServerError); return }
 if len(history)==0 || validateReplicationHistory(r.Context(),history,receiver.custody)!=nil {
  http.Error(w,"destination does not have a valid history prefix",http.StatusConflict); return
 }
 last:=history[len(history)-1]
 if err:=receiver.ensureRecordContent(r.Context(),last); err!=nil { http.Error(w,"destination history content is incomplete",http.StatusConflict); return }
 offer:=payload.Offer
 for _, record := range history {
  if record.Evidence.TransitionID == offer.TransitionID {
   http.Error(w, "custody transition ID already exists in entity history", http.StatusConflict)
   return
  }
 }
 stateDigest,stateErr:=stateHash(last.Snapshot)
 authority,authorityErr:=authorityFromSnapshot(last.Authority)
 authorityDigest:=""
 if authorityErr==nil { authorityDigest,authorityErr=authority.digest() }
 if stateErr!=nil || authorityErr!=nil || !authority.allows(authority.OwnerID,CustodyTransferCapability) ||
  last.Identity.NodeID!=payload.SignerNodeID || offer.FromNodeID!=last.Identity.NodeID ||
  offer.RootCID!=last.Identity.RootCID || offer.ExpectedVersion!=last.Snapshot.Version ||
  offer.PreviousEvidenceHash!=last.Evidence.Hash || offer.StateHash!=stateDigest ||
  offer.AuthorityHash!=authorityDigest {
  http.Error(w,"custody offer does not match destination history head",http.StatusConflict); return
 }
 if err:=receiver.reservations.Reserve(r.Context(),offer); err!=nil {
  http.Error(w,"RootCID is reserved for a different custody offer",http.StatusConflict); return
 }
 acceptancePayload:=custodyAcceptancePayload{Version:custodyProtocolVersion,Offer:offer}
 acceptanceBytes,err:=json.Marshal(acceptancePayload)
 if err!=nil { http.Error(w,"cannot encode custody acceptance",http.StatusInternalServerError); return }
 response:=signedCustodyAcceptance{custodyAcceptancePayload:acceptancePayload,Signature:ed25519.Sign(receiver.privateKey,acceptanceBytes)}
 w.Header().Set("Content-Type","application/json")
 if err:=json.NewEncoder(w).Encode(response); err!=nil { return }
}
