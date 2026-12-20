package per

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// TransitionAuthorization is the verifiable authorization attached to a committed record.
// The public key is resolved from the verifier's trusted actor-key registry, never from
// the record itself.
type TransitionAuthorization struct {
	Algorithm       string  `json:"algorithm"`
	RootCID         RootCID `json:"root_cid"`
	TransitionID    string  `json:"transition_id"`
	ActorID         string  `json:"actor_id"`
	Capability      string  `json:"capability"`
	ExpectedVersion uint64  `json:"expected_version"`
	OperationDigest string  `json:"operation_digest"`
	PayloadDigest   string  `json:"payload_digest"`
	Signature       string  `json:"signature"`
}

// TransitionProofAuthenticator verifies signed proposals and their persisted proofs.
// Implementations must resolve actor keys from trusted configuration or authenticated
// key history; accepting a public key supplied only by the proposal is unsafe.
type TransitionProofAuthenticator interface {
	Authenticator
	AuthenticateTransition(context.Context, RootCID, TransitionRequest) (TransitionAuthorization, error)
	VerifyTransitionAuthorization(context.Context, Record) error
}

type transitionSigningPayload struct {
	Domain          string  `json:"domain"`
	RootCID         RootCID `json:"root_cid"`
	TransitionID    string  `json:"transition_id"`
	ActorID         string  `json:"actor_id"`
	Capability      string  `json:"capability"`
	ExpectedVersion uint64  `json:"expected_version"`
	OperationDigest string  `json:"operation_digest"`
}

const transitionAuthorizationDomain = "prismatec-per/transition-authorization/v1"

// TransitionSigningBytes returns the exact domain-separated bytes an actor signs.
// The operation must have a stable JSON representation; functions and opaque runtime
// values are intentionally rejected by encoding/json.
func TransitionSigningBytes(root RootCID, request TransitionRequest) ([]byte, error) {
	if root == "" || request.ID == "" || request.ActorID == "" || request.Capability == "" || request.Operation == nil {
		return nil, ErrInvalidProposal
	}
	operationJSON, err := json.Marshal(request.Operation)
	if err != nil {
		return nil, fmt.Errorf("%w: operation is not JSON serializable: %v", ErrInvalidProposal, err)
	}
	var canonicalOperation bytes.Buffer
	if err := json.Compact(&canonicalOperation, operationJSON); err != nil {
		return nil, fmt.Errorf("%w: invalid operation JSON: %v", ErrInvalidProposal, err)
	}
	operationDigest := sha256.Sum256(canonicalOperation.Bytes())
	payload := transitionSigningPayload{
		Domain: transitionAuthorizationDomain, RootCID: root,
		TransitionID: request.ID, ActorID: request.ActorID,
		Capability: request.Capability, ExpectedVersion: request.ExpectedVersion,
		OperationDigest: hex.EncodeToString(operationDigest[:]),
	}
	return json.Marshal(payload)
}

// Ed25519TransitionAuthenticator is a process-local trusted actor-key registry.
// Key provisioning/rotation remains an explicit control-plane responsibility.
type Ed25519TransitionAuthenticator struct {
	keys map[string]ed25519.PublicKey
}

func NewEd25519TransitionAuthenticator(keys map[string]ed25519.PublicKey) (*Ed25519TransitionAuthenticator, error) {
	if len(keys) == 0 {
		return nil, ErrInvalidConfig
	}
	copied := make(map[string]ed25519.PublicKey, len(keys))
	for actor, key := range keys {
		if actor == "" || len(key) != ed25519.PublicKeySize {
			return nil, ErrInvalidConfig
		}
		copied[actor] = append(ed25519.PublicKey(nil), key...)
	}
	return &Ed25519TransitionAuthenticator{keys: copied}, nil
}

func (a *Ed25519TransitionAuthenticator) Authenticate(ctx context.Context, actor string) error {
	if a == nil || actor == "" {
		return ErrUnauthorized
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := a.keys[actor]; !ok {
		return ErrUnauthorized
	}
	return nil
}

func (a *Ed25519TransitionAuthenticator) AuthenticateTransition(ctx context.Context, root RootCID, request TransitionRequest) (TransitionAuthorization, error) {
	if err := a.Authenticate(ctx, request.ActorID); err != nil {
		return TransitionAuthorization{}, err
	}
	key := a.keys[request.ActorID]
	signingBytes, err := TransitionSigningBytes(root, request)
	if err != nil {
		return TransitionAuthorization{}, err
	}
	if len(request.AuthorizationSignature) != ed25519.SignatureSize ||
		!ed25519.Verify(key, signingBytes, request.AuthorizationSignature) {
		return TransitionAuthorization{}, ErrUnauthorized
	}
	operationJSON, err := json.Marshal(request.Operation)
	if err != nil {
		return TransitionAuthorization{}, ErrInvalidProposal
	}
	var canonical bytes.Buffer
	if err := json.Compact(&canonical, operationJSON); err != nil {
		return TransitionAuthorization{}, ErrInvalidProposal
	}
	operationDigest := sha256.Sum256(canonical.Bytes())
	payloadDigest := sha256.Sum256(signingBytes)
	return TransitionAuthorization{
		Algorithm: "Ed25519", RootCID: root, TransitionID: request.ID,
		ActorID: request.ActorID, Capability: request.Capability,
		ExpectedVersion: request.ExpectedVersion,
		OperationDigest: hex.EncodeToString(operationDigest[:]),
		PayloadDigest:   hex.EncodeToString(payloadDigest[:]),
		Signature:       hex.EncodeToString(request.AuthorizationSignature),
	}, nil
}

func (a *Ed25519TransitionAuthenticator) VerifyTransitionAuthorization(ctx context.Context, record Record) error {
	if a == nil || record.Authorization == nil {
		return ErrCorruptRecord
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	proof := record.Authorization
	if proof.Algorithm != "Ed25519" || proof.RootCID != record.Identity.RootCID ||
		proof.TransitionID != record.Evidence.TransitionID ||
		proof.ActorID != record.Evidence.ActorID ||
		proof.ExpectedVersion != record.Evidence.FromVersion ||
		proof.PayloadDigest == "" || proof.OperationDigest == "" ||
		record.Evidence.AuthorizationDigest != proof.PayloadDigest {
		return ErrCorruptRecord
	}
	key, ok := a.keys[proof.ActorID]
	if !ok {
		return ErrUnauthorized
	}
	signingBytes, err := json.Marshal(transitionSigningPayload{
		Domain: transitionAuthorizationDomain, RootCID: proof.RootCID,
		TransitionID: proof.TransitionID, ActorID: proof.ActorID,
		Capability: proof.Capability, ExpectedVersion: proof.ExpectedVersion,
		OperationDigest: proof.OperationDigest,
	})
	if err != nil {
		return err
	}
	digest := sha256.Sum256(signingBytes)
	if hex.EncodeToString(digest[:]) != proof.PayloadDigest {
		return ErrCorruptRecord
	}
	signature, err := hex.DecodeString(proof.Signature)
	if err != nil || len(signature) != ed25519.SignatureSize ||
		!ed25519.Verify(key, signingBytes, signature) {
		return ErrCorruptRecord
	}
	return nil
}
