package per

import (
    "context"
    "crypto/rand"
    "encoding/hex"
    "errors"
)

const CustodyTransferCapability = "custody.transfer"

// CustodyOffer binds destination acceptance to one exact entity-history position.
// A destination must already possess and verify the complete history prefix through
// PreviousEvidenceHash, including the state and authority digests below.
type CustodyOffer struct {
    RootCID RootCID `json:"root_cid"`
    FromNodeID NodeID `json:"from_node_id"`
    ToNodeID NodeID `json:"to_node_id"`
    TransitionID string `json:"transition_id"`
    ExpectedVersion uint64 `json:"expected_version"`
    PreviousEvidenceHash string `json:"previous_evidence_hash"`
    StateHash string `json:"state_hash"`
    AuthorityHash string `json:"authority_hash"`
    Challenge string `json:"challenge"`
}

// CustodyAcceptance carries destination proof. Proof verification is delegated to a
// protocol adapter backed by the destination's authenticated key or trust mechanism.
type CustodyAcceptance struct {
    Offer CustodyOffer `json:"offer"`
    Proof []byte `json:"proof"`
}

// CustodyProtocol obtains destination consent and verifies both fresh and historical
// acceptances. Implementations must verify a cryptographic proof bound to every Offer
// field; returning a non-empty byte slice alone is not sufficient.
type CustodyProtocol interface {
    RequestAcceptance(context.Context, CustodyOffer) (CustodyAcceptance, error)
    VerifyAcceptance(context.Context, CustodyOffer, CustodyAcceptance) error
}

// TransferCustody requests a governed change of the entity's current NodeID.
// It has no direct state effect; RequestTransition owns the complete protocol.
type TransferCustody struct { ToNodeID NodeID }

func (TransferCustody) Apply(*MutableState) error { return nil }
func (t TransferCustody) DestinationNode() NodeID { return t.ToNodeID }

func newCustodyOffer(root RootCID, from, to NodeID, transitionID string, version uint64, previous, stateDigest, authorityDigest string) (CustodyOffer, error) {
    if root == "" || from == "" || to == "" || from == to || transitionID == "" || previous == "" || stateDigest == "" || authorityDigest == "" {
        return CustodyOffer{}, ErrInvalidCustodyTransfer
    }
    challenge := make([]byte, 32)
    if _, err := rand.Read(challenge); err != nil { return CustodyOffer{}, err }
    return CustodyOffer{
        RootCID:root, FromNodeID:from, ToNodeID:to, TransitionID:transitionID,
        ExpectedVersion:version, PreviousEvidenceHash:previous, StateHash:stateDigest,
        AuthorityHash:authorityDigest, Challenge:hex.EncodeToString(challenge),
    }, nil
}

func validateAcceptance(ctx context.Context, protocol CustodyProtocol, offer CustodyOffer, acceptance CustodyAcceptance) error {
    if protocol == nil { return ErrCustodyProtocolRequired }
    if acceptance.Offer != offer || len(acceptance.Proof) == 0 { return ErrInvalidCustodyAcceptance }
    if err := protocol.VerifyAcceptance(ctx, offer, acceptance); err != nil {
        return errors.Join(ErrInvalidCustodyAcceptance, err)
    }
    return nil
}

// LocalCustodianVerifier proves that the recovering process controls the key bound
// to the NodeID that currently owns the entity. Historical acceptance alone is not
// sufficient to activate a new process as custodian.
type LocalCustodianVerifier interface {
	VerifyLocalCustodian(NodeID) error
}
