package per

import (
	"bytes"
	"bufio"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const CustodyAcceptanceHTTPPath = "/v1/custody/acceptance"
const custodyProtocolVersion = 1

type custodyRequestPayload struct {
	Version int `json:"version"`
	SignerNodeID NodeID `json:"signer_node_id"`
	Offer CustodyOffer `json:"offer"`
}
type signedCustodyRequest struct {
	custodyRequestPayload
	Signature []byte `json:"signature"`
}
type custodyAcceptancePayload struct {
	Version int `json:"version"`
	Offer CustodyOffer `json:"offer"`
}
type signedCustodyAcceptance struct {
	custodyAcceptancePayload
	Signature []byte `json:"signature"`
}

// CustodyReservationStore durably reserves one exact offer per RootCID.
// A reservation is fail-closed: it is not automatically expired or released.
type CustodyReservationStore interface {
	Reserve(context.Context, CustodyOffer) error
	Verify(context.Context, CustodyOffer) error
	Complete(context.Context, CustodyOffer) error
}
type custodyReservation struct {
	Offer CustodyOffer
	Completed bool
}
type custodyReservationEvent struct {
	Kind string `json:"kind"`
	Offer CustodyOffer `json:"offer"`
}

// validateCustodyOffer is shared by the live reservation path and journal replay.
// Reject incomplete offers before they can consume a durable RootCID reservation.
func validateCustodyOffer(offer CustodyOffer) error {
	challenge, err := hex.DecodeString(offer.Challenge)
	if offer.RootCID == "" || offer.FromNodeID == "" || offer.ToNodeID == "" ||
		offer.FromNodeID == offer.ToNodeID || offer.TransitionID == "" ||
		offer.PreviousEvidenceHash == "" || offer.StateHash == "" ||
		offer.AuthorityHash == "" || err != nil || len(challenge) != 32 {
		return ErrInvalidCustodyTransfer
	}
	return nil
}

// FileCustodyReservations is a durable reservation journal protected by a kernel process lock.
// The kernel releases the lock after process exit; the persistent lock file is reused safely.
type FileCustodyReservations struct {
	mu sync.Mutex
	file durableFile
	lock *processLock
	offers map[RootCID]custodyReservation
}

func OpenFileCustodyReservations(path string) (*FileCustodyReservations, error) {
	if path == "" { return nil, ErrInvalidConfig }
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil { return nil, err }
	lock, err := acquireProcessLock(path + ".lock")
	if err != nil { return nil, fmt.Errorf("per: custody registry cannot be opened: %w", err) }
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	if err != nil { _ = lock.Close(); return nil, err }
	registry := &FileCustodyReservations{file:file,lock:lock,offers:make(map[RootCID]custodyReservation)}
	data, err := os.ReadFile(path)
	if err != nil { registry.Close(); return nil, err }
	if len(data)>0 && data[len(data)-1]!='\n' { registry.Close(); return nil, errors.New("per: custody reservation journal has an incomplete final record") }
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 4096), 64*1024)
	for scanner.Scan() {
		var event custodyReservationEvent
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil { registry.Close(); return nil, fmt.Errorf("per: decode custody reservation: %w",err) }
		if err := validateCustodyOffer(event.Offer); err != nil { registry.Close(); return nil, err }
		previous,exists:=registry.offers[event.Offer.RootCID]
		switch event.Kind {
		case "reserve":
			if !exists { registry.offers[event.Offer.RootCID]=custodyReservation{Offer:event.Offer}; continue }
			if previous.Offer==event.Offer { continue }
			if previous.Completed && event.Offer.FromNodeID==previous.Offer.ToNodeID &&
				event.Offer.ExpectedVersion>previous.Offer.ExpectedVersion &&
				event.Offer.TransitionID!=previous.Offer.TransitionID {
				registry.offers[event.Offer.RootCID]=custodyReservation{Offer:event.Offer}
				continue
			}
			registry.Close(); return nil, ErrCustodyReservationConflict
		case "complete":
			if !exists || previous.Offer!=event.Offer { registry.Close(); return nil, ErrCustodyReservationConflict }
			previous.Completed=true
			registry.offers[event.Offer.RootCID]=previous
		default:
			registry.Close(); return nil, ErrInvalidCustodyTransfer
		}
	}
	if err:=scanner.Err(); err!=nil { registry.Close(); return nil, err }
	return registry,nil
}

func (s *FileCustodyReservations) appendEvent(event custodyReservationEvent) error {
	data,err:=json.Marshal(event); if err!=nil { return err }; data=append(data,'\n')
	info,err:=s.file.Stat(); if err!=nil { return err }; start:=info.Size()
	n,writeErr:=s.file.Write(data)
	if writeErr!=nil || n!=len(data) {
		_ = s.file.Truncate(start); _,_ = s.file.Seek(0,io.SeekEnd); _ = s.file.Sync()
		if writeErr!=nil { return writeErr }; return io.ErrShortWrite
	}
	if err:=s.file.Sync(); err!=nil {
		_ = s.file.Truncate(start); _,_ = s.file.Seek(0,io.SeekEnd); _ = s.file.Sync()
		return err
	}
	return nil
}
func (s *FileCustodyReservations) Reserve(ctx context.Context, offer CustodyOffer) error {
	if err:=ctx.Err(); err!=nil { return err }
	if err := validateCustodyOffer(offer); err != nil { return err }
	s.mu.Lock(); defer s.mu.Unlock()
	if s.file==nil { return errors.New("per: custody reservation registry is closed") }
	if previous,ok:=s.offers[offer.RootCID]; ok {
		if previous.Offer==offer { return nil }
		if !previous.Completed || offer.FromNodeID!=previous.Offer.ToNodeID ||
			offer.ExpectedVersion<=previous.Offer.ExpectedVersion ||
			offer.TransitionID==previous.Offer.TransitionID {
			return ErrCustodyReservationConflict
		}
	}
	if err:=s.appendEvent(custodyReservationEvent{Kind:"reserve",Offer:offer}); err!=nil { return err }
	s.offers[offer.RootCID]=custodyReservation{Offer:offer}
	return nil
}
func (s *FileCustodyReservations) Verify(ctx context.Context, offer CustodyOffer) error {
	if err:=ctx.Err(); err!=nil { return err }
	s.mu.Lock(); defer s.mu.Unlock()
	if s.file==nil { return errors.New("per: custody reservation registry is closed") }
	reservation,ok:=s.offers[offer.RootCID]
	if !ok || reservation.Offer!=offer || reservation.Completed { return ErrCustodyReservationConflict }
	return nil
}
func (s *FileCustodyReservations) Complete(ctx context.Context, offer CustodyOffer) error {
	if err:=ctx.Err(); err!=nil { return err }
	s.mu.Lock(); defer s.mu.Unlock()
	if s.file==nil { return errors.New("per: custody reservation registry is closed") }
	reservation,ok:=s.offers[offer.RootCID]
	if !ok || reservation.Offer!=offer { return ErrCustodyReservationConflict }
	if reservation.Completed { return nil }
	if err:=s.appendEvent(custodyReservationEvent{Kind:"complete",Offer:offer}); err!=nil { return err }
	reservation.Completed=true
	s.offers[offer.RootCID]=reservation
	return nil
}
func (s *FileCustodyReservations) Close() error {
	s.mu.Lock(); defer s.mu.Unlock()
	if s.file==nil { return nil }
	syncErr:=s.file.Sync()
	closeErr:=s.file.Close()
	lockCloseErr:=s.lock.Close()
	s.file=nil; s.lock=nil
	return errors.Join(syncErr,closeErr,lockCloseErr)
}

// HTTPRemoteCustodyProtocol requests destination acceptance over authenticated HTTPS
// and verifies the returned Ed25519 signature against a pinned NodeID key.
type HTTPRemoteCustodyProtocolConfig struct {
	SourceNodeID NodeID
	SourcePrivateKey ed25519.PrivateKey
	DestinationEndpoints map[NodeID]string
	DestinationKeys map[NodeID]ed25519.PublicKey
	Client *http.Client
	AllowInsecureHTTP bool
}
type HTTPRemoteCustodyProtocol struct {
	source NodeID
	privateKey ed25519.PrivateKey
	endpoints map[NodeID]string
	keys map[NodeID]ed25519.PublicKey
	client *http.Client
}
func NewHTTPRemoteCustodyProtocol(config HTTPRemoteCustodyProtocolConfig) (*HTTPRemoteCustodyProtocol,error) {
	if config.SourceNodeID=="" || len(config.SourcePrivateKey)!=ed25519.PrivateKeySize || len(config.DestinationKeys)==0 { return nil,ErrInvalidConfig }
	endpoints:=make(map[NodeID]string,len(config.DestinationEndpoints))
	for node,endpoint:=range config.DestinationEndpoints {
		parsed,err:=url.Parse(endpoint)
		if node=="" || err!=nil || parsed.Host=="" || parsed.User!=nil || parsed.Fragment!="" || parsed.RawQuery!="" || parsed.Path!="" { return nil,ErrInvalidConfig }
		if parsed.Scheme!="https" && !(config.AllowInsecureHTTP && parsed.Scheme=="http") { return nil,ErrInvalidConfig }
		endpoints[node]=endpoint+CustodyAcceptanceHTTPPath
	}
	keys:=make(map[NodeID]ed25519.PublicKey,len(config.DestinationKeys))
	for node,key:=range config.DestinationKeys {
		if node=="" || len(key)!=ed25519.PublicKeySize { return nil,ErrInvalidConfig }
		keys[node]=append(ed25519.PublicKey(nil),key...)
	}
	for node:=range endpoints { if len(keys[node])==0 { return nil,fmt.Errorf("%w: missing pinned destination key for %s",ErrInvalidConfig,node) } }
	localPublic,ok:=keys[config.SourceNodeID]
	if !ok || !bytes.Equal(localPublic,config.SourcePrivateKey.Public().(ed25519.PublicKey)) {
		return nil,fmt.Errorf("%w: source private key does not match pinned local NodeID key",ErrInvalidConfig)
	}
	client:=&http.Client{Timeout:10*time.Second,CheckRedirect:func(*http.Request,[]*http.Request) error { return http.ErrUseLastResponse }}
	if config.Client!=nil { copied:=*config.Client; copied.CheckRedirect=func(*http.Request,[]*http.Request) error { return http.ErrUseLastResponse }; client=&copied }
	return &HTTPRemoteCustodyProtocol{source:config.SourceNodeID,privateKey:append(ed25519.PrivateKey(nil),config.SourcePrivateKey...),endpoints:endpoints,keys:keys,client:client},nil
}
func (p *HTTPRemoteCustodyProtocol) RequestAcceptance(ctx context.Context,offer CustodyOffer) (CustodyAcceptance,error) {
	endpoint,ok:=p.endpoints[offer.ToNodeID]; if !ok { return CustodyAcceptance{},ErrInvalidCustodyTransfer }
	payload:=custodyRequestPayload{Version:custodyProtocolVersion,SignerNodeID:p.source,Offer:offer}
	canonical,err:=json.Marshal(payload); if err!=nil { return CustodyAcceptance{},err }
	envelope:=signedCustodyRequest{custodyRequestPayload:payload,Signature:ed25519.Sign(p.privateKey,canonical)}
	body,err:=json.Marshal(envelope); if err!=nil { return CustodyAcceptance{},err }
	request,err:=http.NewRequestWithContext(ctx,http.MethodPost,endpoint,bytes.NewReader(body)); if err!=nil { return CustodyAcceptance{},err }
	request.Header.Set("Content-Type","application/json")
	response,err:=p.client.Do(request); if err!=nil { return CustodyAcceptance{},fmt.Errorf("per: request remote custody acceptance: %w",err) }
	defer response.Body.Close()
	if response.StatusCode!=http.StatusOK { _,_=io.Copy(io.Discard,io.LimitReader(response.Body,4096)); return CustodyAcceptance{},fmt.Errorf("per: custody destination returned HTTP %d",response.StatusCode) }
	response.Body=http.MaxBytesReader(nil,response.Body,64*1024)
	decoder:=json.NewDecoder(response.Body); decoder.DisallowUnknownFields()
	var signed signedCustodyAcceptance
	if err:=decoder.Decode(&signed); err!=nil { return CustodyAcceptance{},fmt.Errorf("per: decode custody acceptance: %w",err) }
	var trailing any; if err:=decoder.Decode(&trailing); err!=io.EOF { return CustodyAcceptance{},errors.New("per: invalid trailing custody acceptance data") }
	if signed.Version!=custodyProtocolVersion || signed.Offer!=offer { return CustodyAcceptance{},ErrInvalidCustodyAcceptance }
	acceptance:=CustodyAcceptance{Offer:offer,Proof:append([]byte(nil),signed.Signature...)}
	if err:=p.VerifyAcceptance(ctx,offer,acceptance); err!=nil { return CustodyAcceptance{},err }
	return acceptance,nil
}
func (p *HTTPRemoteCustodyProtocol) VerifyAcceptance(_ context.Context,offer CustodyOffer,acceptance CustodyAcceptance) error {
	key,ok:=p.keys[offer.ToNodeID]
	if !ok || acceptance.Offer!=offer || len(acceptance.Proof)!=ed25519.SignatureSize { return ErrInvalidCustodyAcceptance }
	payload:=custodyAcceptancePayload{Version:custodyProtocolVersion,Offer:offer}
	canonical,err:=json.Marshal(payload); if err!=nil { return err }
	if !ed25519.Verify(key,canonical,acceptance.Proof) { return ErrInvalidCustodyAcceptance }
	return nil
}

// VerifyLocalCustodian prevents a process from activating a transferred entity merely
// by supplying the destination NodeID in Config. The adapter's private key must match
// the pinned public key for its own NodeID.
func (p *HTTPRemoteCustodyProtocol) VerifyLocalCustodian(node NodeID) error {
	if node!=p.source { return ErrCustodyIdentityMismatch }
	publicKey,ok:=p.keys[node]
	if !ok || !bytes.Equal(publicKey,p.privateKey.Public().(ed25519.PublicKey)) { return ErrCustodyIdentityMismatch }
	return nil
}
