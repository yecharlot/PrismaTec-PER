package per

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

const (
	ANSOwnerPublicKeyStateKey         = "per.ans.owner.ed25519"
	ansOwnerTransferSignatureStateKey = "per.ans.owner.transfer.signature"
)

// BindANSOwnerKeyOperation establishes the first application-owner key. It can
// only be used through an authorized transition with capability ans:owner:bind.
type BindANSOwnerKeyOperation struct {
	PublicKey ed25519.PublicKey
}

func (o BindANSOwnerKeyOperation) Apply(state *MutableState) error {
	if state == nil || len(o.PublicKey) != ed25519.PublicKeySize {
		return ErrInvalidProposal
	}
	if current, exists := state.Value(ANSOwnerPublicKeyStateKey); exists && current != "" {
		return ErrUnauthorized
	}
	state.Set(ANSOwnerPublicKeyStateKey, hex.EncodeToString(o.PublicKey))
	return nil
}

// TransferANSOwnerKeyOperation transfers ownership. The previous owner signs
// the domain-separated payload returned by ANSOwnerTransferSigningBytes.
type TransferANSOwnerKeyOperation struct {
	PublicKey ed25519.PublicKey
	Signature []byte
}

func (o TransferANSOwnerKeyOperation) Apply(state *MutableState) error {
	if state == nil || len(o.PublicKey) != ed25519.PublicKeySize || len(o.Signature) != ed25519.SignatureSize {
		return ErrInvalidProposal
	}
	state.Set(ANSOwnerPublicKeyStateKey, hex.EncodeToString(o.PublicKey))
	state.Set(ansOwnerTransferSignatureStateKey, hex.EncodeToString(o.Signature))
	return nil
}

type ansOwnerTransferPayload struct {
	Domain          string  `json:"domain"`
	RootCID         RootCID `json:"root_cid"`
	ExpectedVersion uint64  `json:"expected_version"`
	TransitionID    string  `json:"transition_id"`
	NewOwnerKey     []byte  `json:"new_owner_key"`
}

// ANSOwnerTransferSigningBytes returns the exact bytes the current owner must sign.
func ANSOwnerTransferSigningBytes(root RootCID, expectedVersion uint64, transitionID string, newOwnerKey ed25519.PublicKey) ([]byte, error) {
	if root == "" || transitionID == "" || len(newOwnerKey) != ed25519.PublicKeySize {
		return nil, ErrInvalidProposal
	}
	return json.Marshal(ansOwnerTransferPayload{
		Domain: "prismatec-per/ans-owner-transfer/v1", RootCID: root,
		ExpectedVersion: expectedVersion, TransitionID: transitionID,
		NewOwnerKey: append([]byte(nil), newOwnerKey...),
	})
}

func validateANSOwnerTransition(root RootCID, version uint64, request TransitionRequest, before, after map[string]string) error {
	oldKey, oldSet := before[ANSOwnerPublicKeyStateKey]
	newKey, newSet := after[ANSOwnerPublicKeyStateKey]
	oldSignature := before[ansOwnerTransferSignatureStateKey]
	newSignature := after[ansOwnerTransferSignatureStateKey]

	if oldSet && oldKey == "" || newSet && newKey == "" {
		return ErrUnauthorized
	}
	if !oldSet || oldKey == "" {
		if !newSet || newKey == "" {
			if oldSignature != newSignature {
				return ErrUnauthorized
			}
			return nil
		}
		op, ok := request.Operation.(BindANSOwnerKeyOperation)
		if !ok || request.Capability != "ans:owner:bind" || hex.EncodeToString(op.PublicKey) != newKey ||
			newSignature != oldSignature {
			return ErrUnauthorized
		}
		return nil
	}
	if !newSet || newKey == "" {
		return ErrUnauthorized
	}
	if oldKey == newKey {
		if newSignature != oldSignature {
			return ErrUnauthorized
		}
		return nil
	}
	op, ok := request.Operation.(TransferANSOwnerKeyOperation)
	if !ok || request.Capability != "ans:owner:transfer" ||
		hex.EncodeToString(op.PublicKey) != newKey ||
		hex.EncodeToString(op.Signature) != newSignature {
		return ErrUnauthorized
	}
	oldPublicKey, err := hex.DecodeString(oldKey)
	if err != nil || len(oldPublicKey) != ed25519.PublicKeySize {
		return ErrCorruptRecord
	}
	payload, err := ANSOwnerTransferSigningBytes(root, version, request.ID, op.PublicKey)
	if err != nil || !ed25519.Verify(ed25519.PublicKey(oldPublicKey), payload, op.Signature) {
		return ErrUnauthorized
	}
	return nil
}

// RootANSRecordAuthorizer verifies the complete entity history before accepting
// an ANS record. A provider/custodian signature alone never grants name ownership.
type RootANSRecordAuthorizer struct {
	records RecordLoader
}

func NewANSRecordAuthorizer(records RecordLoader) (*RootANSRecordAuthorizer, error) {
	if records == nil {
		return nil, ErrInvalidConfig
	}
	return &RootANSRecordAuthorizer{records: records}, nil
}

func (a *RootANSRecordAuthorizer) AuthorizeANSRecord(ctx context.Context, ans ANSRecord) error {
	if a == nil || a.records == nil || ans.RootCID == "" || ans.Version == 0 || ans.EntityVersion == 0 ||
		len(ans.OwnerKey) != ed25519.PublicKeySize || verifyANSRecord(ans) != nil {
		return ErrANSUnauthorized
	}
	records, err := a.records.LoadRecords(ctx, ans.RootCID)
	if err != nil {
		return fmt.Errorf("%w: entity history unavailable: %v", ErrANSUnauthorized, err)
	}
	if len(records) == 0 || ans.EntityVersion > uint64(len(records)) {
		return ErrANSUnauthorized
	}

	var previousKey, previousSignature, previousEvidenceHash string
	var ownerAuthorityVersion uint64
	for index, record := range records {
		version := uint64(index + 1)
		if record.Identity.RootCID != ans.RootCID ||
			record.Snapshot.Version != version ||
			record.Evidence.FromVersion != version-1 ||
			record.Evidence.PreviousHash != previousEvidenceHash ||
			verifyRecord(record) != nil {
			return ErrCorruptRecord
		}
		previousEvidenceHash = record.Evidence.Hash

		state := record.Snapshot.Data()
		currentKey, exists := state[ANSOwnerPublicKeyStateKey]
		currentSignature := state[ansOwnerTransferSignatureStateKey]
		if !exists || currentKey == "" {
			if previousKey != "" || currentSignature != previousSignature {
				return ErrCorruptRecord
			}
			continue
		}
		decodedKey, decodeErr := hex.DecodeString(currentKey)
		if decodeErr != nil || len(decodedKey) != ed25519.PublicKeySize {
			return ErrCorruptRecord
		}
		if previousKey == "" {
			if currentSignature != "" {
				return ErrCorruptRecord
			}
			ownerAuthorityVersion = version
		} else if currentKey != previousKey {
			oldKey, oldErr := hex.DecodeString(previousKey)
			signature, sigErr := hex.DecodeString(currentSignature)
			payload, payloadErr := ANSOwnerTransferSigningBytes(ans.RootCID, version-1, record.Evidence.TransitionID, ed25519.PublicKey(decodedKey))
			if oldErr != nil || sigErr != nil || payloadErr != nil ||
				!ed25519.Verify(ed25519.PublicKey(oldKey), payload, signature) {
				return ErrCorruptRecord
			}
			// A new owner cannot bind an ANS record to a PER entity version
			// before the transition that established that owner's authority.
			ownerAuthorityVersion = version
		} else if currentSignature != previousSignature {
			return ErrCorruptRecord
		}
		previousKey, previousSignature = currentKey, currentSignature
	}
	if ownerAuthorityVersion == 0 || ans.EntityVersion < ownerAuthorityVersion ||
		hex.EncodeToString(ans.OwnerKey) != previousKey {
		return ErrANSUnauthorized
	}
	return nil
}
