package per

import (
	"bytes"
	"errors"
	"testing"

	"github.com/libp2p/go-libp2p"
)

func TestPrivateKeyEnvelopeRoundTripAndBinding(t *testing.T) {
	sender, err := libp2p.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sender.Close()
	recipient, err := libp2p.New()
	if err != nil {
		t.Fatal(err)
	}
	defer recipient.Close()
	recipientPrivate, err := GenerateKeyAgreementPrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	recipientIdentity, err := NewKeyAgreementIdentity(recipient, recipientPrivate)
	if err != nil {
		t.Fatal(err)
	}
	recipientHostKey := recipient.Peerstore().PubKey(recipient.ID())
	if err := VerifyKeyAgreementIdentity(recipientIdentity, recipientHostKey); err != nil {
		t.Fatal(err)
	}

	contentCID, err := ContentCID([]byte("ciphertext-addressed-block"))
	if err != nil {
		t.Fatal(err)
	}
	key, err := GeneratePrivateBlockKey()
	if err != nil {
		t.Fatal(err)
	}
	root, namespace := RootCID("root-key-envelope"), "documents/private"
	envelope, err := SealPrivateBlockKey(sender, recipientIdentity, recipientHostKey, root, namespace, contentCID, key)
	if err != nil {
		t.Fatal(err)
	}

	opened, err := OpenPrivateBlockKey(
		recipientIdentity, recipientPrivate, recipientHostKey, envelope,
		sender.Peerstore().PubKey(sender.ID()), root, namespace, contentCID,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(opened[:], key[:]) {
		t.Fatal("opened content key differs from sealed key")
	}

	if _, err := OpenPrivateBlockKey(
		recipientIdentity, recipientPrivate, recipientHostKey, envelope,
		sender.Peerstore().PubKey(sender.ID()), RootCID("other-root"), namespace, contentCID,
	); !errors.Is(err, ErrPrivateContentAccessDenied) {
		t.Fatalf("wrong RootCID error=%v, want access denied", err)
	}

	tampered := envelope
	tampered.Ciphertext = append([]byte(nil), envelope.Ciphertext...)
	tampered.Ciphertext[len(tampered.Ciphertext)-1] ^= 0x01
	if _, err := OpenPrivateBlockKey(
		recipientIdentity, recipientPrivate, recipientHostKey, tampered,
		sender.Peerstore().PubKey(sender.ID()), root, namespace, contentCID,
	); !errors.Is(err, ErrPrivateContentAccessDenied) {
		t.Fatalf("tampered envelope error=%v, want access denied", err)
	}

	otherRecipientKey, err := GenerateKeyAgreementPrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenPrivateBlockKey(
		recipientIdentity, otherRecipientKey, recipientHostKey, envelope,
		sender.Peerstore().PubKey(sender.ID()), root, namespace, contentCID,
	); !errors.Is(err, ErrPrivateContentAccessDenied) {
		t.Fatalf("wrong recipient private key error=%v, want access denied", err)
	}
}

func TestKeyAgreementIdentityRejectsSubstitution(t *testing.T) {
	recipient, err := libp2p.New()
	if err != nil {
		t.Fatal(err)
	}
	defer recipient.Close()
	other, err := libp2p.New()
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	privateKey, err := GenerateKeyAgreementPrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	identity, err := NewKeyAgreementIdentity(recipient, privateKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyKeyAgreementIdentity(identity, other.Peerstore().PubKey(other.ID())); !errors.Is(err, ErrPrivateContentAccessDenied) {
		t.Fatalf("substituted host key error=%v, want access denied", err)
	}
}
