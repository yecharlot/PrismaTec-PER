package per

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"

	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/peer"
)

const privateKeyEnvelopeVersion = 1

// KeyAgreementIdentity binds an X25519 public key to an authenticated libp2p
// PeerID. The corresponding X25519 private key remains under application control.
type KeyAgreementIdentity struct {
	PeerID    string `json:"peer_id"`
	PublicKey []byte `json:"public_key"`
	Signature []byte `json:"signature"`
}

type keyAgreementIdentityPayload struct {
	Domain    string `json:"domain"`
	PeerID    string `json:"peer_id"`
	PublicKey []byte `json:"public_key"`
}

func GenerateKeyAgreementPrivateKey() (*ecdh.PrivateKey, error) {
	return ecdh.X25519().GenerateKey(rand.Reader)
}

// NewKeyAgreementIdentity signs the recipient's X25519 public key with the
// host's Ed25519 identity, preventing an unauthenticated key-substitution attack.
func NewKeyAgreementIdentity(h host.Host, privateKey *ecdh.PrivateKey) (KeyAgreementIdentity, error) {
	if h == nil || privateKey == nil {
		return KeyAgreementIdentity{}, ErrInvalidConfig
	}
	hostKey := h.Peerstore().PrivKey(h.ID())
	if hostKey == nil || hostKey.Type() != crypto.Ed25519 {
		return KeyAgreementIdentity{}, ErrInvalidConfig
	}
	identity := KeyAgreementIdentity{PeerID: h.ID().String(), PublicKey: privateKey.PublicKey().Bytes()}
	payload, err := keyAgreementIdentitySigningBytes(identity)
	if err != nil {
		return KeyAgreementIdentity{}, err
	}
	identity.Signature, err = hostKey.Sign(payload)
	if err != nil {
		return KeyAgreementIdentity{}, fmt.Errorf("per: sign key agreement identity: %w", err)
	}
	return identity, nil
}

func keyAgreementIdentitySigningBytes(identity KeyAgreementIdentity) ([]byte, error) {
	if identity.PeerID == "" || len(identity.PublicKey) != 32 {
		return nil, ErrInvalidConfig
	}
	if _, err := peer.Decode(identity.PeerID); err != nil {
		return nil, ErrInvalidConfig
	}
	return json.Marshal(keyAgreementIdentityPayload{
		Domain:    "PrismaTec-PER/key-agreement-identity/v1",
		PeerID:    identity.PeerID,
		PublicKey: identity.PublicKey,
	})
}

func VerifyKeyAgreementIdentity(identity KeyAgreementIdentity, hostPublicKey crypto.PubKey) error {
	if hostPublicKey == nil || hostPublicKey.Type() != crypto.Ed25519 {
		return ErrPrivateContentAccessDenied
	}
	derived, err := peer.IDFromPublicKey(hostPublicKey)
	if err != nil || derived.String() != identity.PeerID {
		return ErrPrivateContentAccessDenied
	}
	payload, err := keyAgreementIdentitySigningBytes(identity)
	if err != nil {
		return ErrPrivateContentAccessDenied
	}
	valid, err := hostPublicKey.Verify(payload, identity.Signature)
	if err != nil || !valid {
		return ErrPrivateContentAccessDenied
	}
	return nil
}

// PrivateKeyEnvelope encrypts one content key to a recipient's signed X25519
// identity. The envelope is additionally signed by the sender's libp2p identity.
type PrivateKeyEnvelope struct {
	SchemaVersion      int     `json:"schema_version"`
	RootCID            RootCID `json:"root_cid"`
	Namespace          string  `json:"namespace"`
	ContentCID         string  `json:"content_cid"`
	SenderPeerID       string  `json:"sender_peer_id"`
	RecipientPeerID    string  `json:"recipient_peer_id"`
	EphemeralPublicKey []byte  `json:"ephemeral_public_key"`
	Nonce              []byte  `json:"nonce"`
	Ciphertext         []byte  `json:"ciphertext"`
	Signature          []byte  `json:"signature"`
}

type privateKeyEnvelopeAAD struct {
	SchemaVersion      int     `json:"schema_version"`
	RootCID            RootCID `json:"root_cid"`
	Namespace          string  `json:"namespace"`
	ContentCID         string  `json:"content_cid"`
	SenderPeerID       string  `json:"sender_peer_id"`
	RecipientPeerID    string  `json:"recipient_peer_id"`
	EphemeralPublicKey []byte  `json:"ephemeral_public_key"`
}

type privateKeyEnvelopeSigningPayload struct {
	privateKeyEnvelopeAAD
	Nonce      []byte `json:"nonce"`
	Ciphertext []byte `json:"ciphertext"`
}

func (e PrivateKeyEnvelope) aad() privateKeyEnvelopeAAD {
	return privateKeyEnvelopeAAD{
		SchemaVersion: e.SchemaVersion, RootCID: e.RootCID, Namespace: e.Namespace,
		ContentCID: e.ContentCID, SenderPeerID: e.SenderPeerID,
		RecipientPeerID: e.RecipientPeerID, EphemeralPublicKey: e.EphemeralPublicKey,
	}
}

func (e PrivateKeyEnvelope) signingBytes() ([]byte, error) {
	return json.Marshal(privateKeyEnvelopeSigningPayload{
		privateKeyEnvelopeAAD: e.aad(), Nonce: e.Nonce, Ciphertext: e.Ciphertext,
	})
}

func privateKeyEnvelopeSalt(aad privateKeyEnvelopeAAD) ([]byte, error) {
	encoded, err := json.Marshal(aad)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(encoded)
	return sum[:], nil
}

// SealPrivateBlockKey creates a forward-secret X25519 + HKDF-SHA256 + AES-256-GCM
// envelope. Both the recipient key binding and sender envelope are identity-signed.
func SealPrivateBlockKey(sender host.Host, recipient KeyAgreementIdentity, recipientHostKey crypto.PubKey, root RootCID, namespace, contentCID string, key PrivateBlockKey) (PrivateKeyEnvelope, error) {
	if sender == nil || root == "" || namespace == "" {
		return PrivateKeyEnvelope{}, ErrInvalidConfig
	}
	if err := VerifyKeyAgreementIdentity(recipient, recipientHostKey); err != nil {
		return PrivateKeyEnvelope{}, err
	}
	if _, err := decodeRawCID(contentCID); err != nil {
		return PrivateKeyEnvelope{}, ErrInvalidCapability
	}
	senderPrivate := sender.Peerstore().PrivKey(sender.ID())
	if senderPrivate == nil || senderPrivate.Type() != crypto.Ed25519 {
		return PrivateKeyEnvelope{}, ErrInvalidConfig
	}
	recipientPublic, err := ecdh.X25519().NewPublicKey(recipient.PublicKey)
	if err != nil {
		return PrivateKeyEnvelope{}, ErrPrivateContentAccessDenied
	}
	ephemeral, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return PrivateKeyEnvelope{}, err
	}
	shared, err := ephemeral.ECDH(recipientPublic)
	if err != nil {
		return PrivateKeyEnvelope{}, ErrPrivateContentAccessDenied
	}
	defer zeroBytes(shared)

	envelope := PrivateKeyEnvelope{
		SchemaVersion: privateKeyEnvelopeVersion, RootCID: root, Namespace: namespace,
		ContentCID: contentCID, SenderPeerID: sender.ID().String(),
		RecipientPeerID: recipient.PeerID, EphemeralPublicKey: ephemeral.PublicKey().Bytes(),
	}
	aadBytes, err := json.Marshal(envelope.aad())
	if err != nil {
		return PrivateKeyEnvelope{}, err
	}
	salt, err := privateKeyEnvelopeSalt(envelope.aad())
	if err != nil {
		return PrivateKeyEnvelope{}, err
	}
	wrappingKey := hkdfSHA256(shared, salt, []byte("PrismaTec-PER/private-key-envelope/v1"), 32)
	defer zeroBytes(wrappingKey)
	block, err := aes.NewCipher(wrappingKey)
	if err != nil {
		return PrivateKeyEnvelope{}, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return PrivateKeyEnvelope{}, err
	}
	envelope.Nonce = make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, envelope.Nonce); err != nil {
		return PrivateKeyEnvelope{}, err
	}
	envelope.Ciphertext = aead.Seal(nil, envelope.Nonce, key[:], aadBytes)
	signingBytes, err := envelope.signingBytes()
	if err != nil {
		return PrivateKeyEnvelope{}, err
	}
	envelope.Signature, err = senderPrivate.Sign(signingBytes)
	if err != nil {
		return PrivateKeyEnvelope{}, fmt.Errorf("per: sign private key envelope: %w", err)
	}
	return envelope, nil
}

// OpenPrivateBlockKey authenticates the sender and recipient identity bindings,
// validates the exact content scope, and decrypts the 256-bit content key.
func OpenPrivateBlockKey(recipient KeyAgreementIdentity, recipientPrivate *ecdh.PrivateKey, recipientHostKey crypto.PubKey, envelope PrivateKeyEnvelope, senderHostKey crypto.PubKey, root RootCID, namespace, contentCID string) (PrivateBlockKey, error) {
	if recipientPrivate == nil || senderHostKey == nil || senderHostKey.Type() != crypto.Ed25519 || root == "" || namespace == "" {
		return PrivateBlockKey{}, ErrPrivateContentAccessDenied
	}
	if err := VerifyKeyAgreementIdentity(recipient, recipientHostKey); err != nil {
		return PrivateBlockKey{}, err
	}
	if _, err := decodeRawCID(contentCID); err != nil {
		return PrivateBlockKey{}, ErrPrivateContentAccessDenied
	}
	if !bytesEqual(recipientPrivate.PublicKey().Bytes(), recipient.PublicKey) ||
		envelope.SchemaVersion != privateKeyEnvelopeVersion ||
		envelope.RecipientPeerID != recipient.PeerID ||
		envelope.RootCID != root || envelope.Namespace != namespace || envelope.ContentCID != contentCID ||
		len(envelope.Nonce) != 12 || len(envelope.EphemeralPublicKey) != 32 {
		return PrivateBlockKey{}, ErrPrivateContentAccessDenied
	}
	senderID, err := peer.IDFromPublicKey(senderHostKey)
	if err != nil || senderID.String() != envelope.SenderPeerID {
		return PrivateBlockKey{}, ErrPrivateContentAccessDenied
	}
	signingBytes, err := envelope.signingBytes()
	if err != nil {
		return PrivateBlockKey{}, ErrPrivateContentAccessDenied
	}
	valid, err := senderHostKey.Verify(signingBytes, envelope.Signature)
	if err != nil || !valid {
		return PrivateBlockKey{}, ErrPrivateContentAccessDenied
	}

	ephemeralPublic, err := ecdh.X25519().NewPublicKey(envelope.EphemeralPublicKey)
	if err != nil {
		return PrivateBlockKey{}, ErrPrivateContentAccessDenied
	}
	shared, err := recipientPrivate.ECDH(ephemeralPublic)
	if err != nil {
		return PrivateBlockKey{}, ErrPrivateContentAccessDenied
	}
	defer zeroBytes(shared)
	salt, err := privateKeyEnvelopeSalt(envelope.aad())
	if err != nil {
		return PrivateBlockKey{}, ErrPrivateContentAccessDenied
	}
	wrappingKey := hkdfSHA256(shared, salt, []byte("PrismaTec-PER/private-key-envelope/v1"), 32)
	defer zeroBytes(wrappingKey)
	block, err := aes.NewCipher(wrappingKey)
	if err != nil {
		return PrivateBlockKey{}, ErrPrivateContentAccessDenied
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return PrivateBlockKey{}, ErrPrivateContentAccessDenied
	}
	aadBytes, err := json.Marshal(envelope.aad())
	if err != nil {
		return PrivateBlockKey{}, ErrPrivateContentAccessDenied
	}
	plaintext, err := aead.Open(nil, envelope.Nonce, envelope.Ciphertext, aadBytes)
	if err != nil || len(plaintext) != privateBlockKeySize {
		return PrivateBlockKey{}, ErrPrivateContentAccessDenied
	}
	defer zeroBytes(plaintext)
	var key PrivateBlockKey
	copy(key[:], plaintext)
	return key, nil
}

func hkdfSHA256(secret, salt, info []byte, size int) []byte {
	extract := hmac.New(sha256.New, salt)
	_, _ = extract.Write(secret)
	prk := extract.Sum(nil)
	defer zeroBytes(prk)
	output := make([]byte, 0, size)
	var previous []byte
	defer func() { zeroBytes(previous) }()
	for counter := byte(1); len(output) < size; counter++ {
		expand := hmac.New(sha256.New, prk)
		_, _ = expand.Write(previous)
		_, _ = expand.Write(info)
		_, _ = expand.Write([]byte{counter})
		next := expand.Sum(nil)
		zeroBytes(previous)
		previous = next
		remaining := size - len(output)
		if remaining > len(previous) {
			remaining = len(previous)
		}
		output = append(output, previous[:remaining]...)
	}
	return output
}

func bytesEqual(left, right []byte) bool {
	if len(left) != len(right) {
		return false
	}
	var difference byte
	for i := range left {
		difference |= left[i] ^ right[i]
	}
	return difference == 0
}

func zeroBytes(value []byte) {
	for i := range value {
		value[i] = 0
	}
}
