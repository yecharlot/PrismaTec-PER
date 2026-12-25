package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func TestRootAuthorityTrustFromEnvLoadsPinnedKeysAndAnchors(t *testing.T) {
	publicKey, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	root := per.RootCID("root:admin-trust-config")
	anchor := per.RootAuthorityAnchor{
		RootCID: root, BootstrapVersion: 1, BootstrapEvidenceHash: strings.Repeat("a", 64),
		OwnerActorID: "owner", OwnerPublicKey: hex.EncodeToString(publicKey),
	}
	keysJSON, err := json.Marshal(map[string]string{"owner": hex.EncodeToString(publicKey)})
	if err != nil {
		t.Fatal(err)
	}
	anchorsJSON, err := json.Marshal(map[string]per.RootAuthorityAnchor{string(root): anchor})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	keysPath := filepath.Join(dir, "trusted-keys.json")
	anchorsPath := filepath.Join(dir, "authority-anchors.json")
	if err := os.WriteFile(keysPath, keysJSON, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(anchorsPath, anchorsJSON, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PER_TRANSITION_TRUSTED_KEYS_FILE", keysPath)
	t.Setenv("PER_ROOT_AUTHORITY_ANCHORS_FILE", anchorsPath)

	authenticator, anchors, err := rootAuthorityTrustFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if authenticator == nil || len(anchors) != 1 {
		t.Fatalf("authenticator=%v anchors=%d", authenticator != nil, len(anchors))
	}
	resolver, ok := any(authenticator).(per.TrustedActorKeyResolver)
	if !ok {
		t.Fatal("configured authenticator does not expose trusted actor keys")
	}
	resolved, exists := resolver.PublicKeyForActor("owner")
	if !exists || !resolved.Equal(publicKey) {
		t.Fatal("trusted owner key was not loaded exactly")
	}
}

func TestRootAuthorityTrustFromEnvRejectsIncompleteOrMismatchedTrust(t *testing.T) {
	dir := t.TempDir()
	keysPath := filepath.Join(dir, "trusted-keys.json")
	if err := os.WriteFile(keysPath, []byte(`{"owner":"`+hex.EncodeToString(make([]byte, ed25519.PublicKeySize))+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PER_TRANSITION_TRUSTED_KEYS_FILE", keysPath)
	t.Setenv("PER_ROOT_AUTHORITY_ANCHORS_FILE", "")
	if _, _, err := rootAuthorityTrustFromEnv(); err == nil {
		t.Fatal("incomplete trust configuration was accepted")
	}

	trustedPublic, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	anchorPublic, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keysPath, []byte(`{"owner":"`+hex.EncodeToString(trustedPublic)+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	root := per.RootCID("root:mismatched-owner-key")
	anchor := per.RootAuthorityAnchor{
		RootCID: root, BootstrapVersion: 1, BootstrapEvidenceHash: strings.Repeat("b", 64),
		OwnerActorID: "owner", OwnerPublicKey: hex.EncodeToString(anchorPublic),
	}
	anchorsJSON, err := json.Marshal(map[string]per.RootAuthorityAnchor{string(root): anchor})
	if err != nil {
		t.Fatal(err)
	}
	anchorsPath := filepath.Join(dir, "authority-anchors.json")
	if err := os.WriteFile(anchorsPath, anchorsJSON, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PER_ROOT_AUTHORITY_ANCHORS_FILE", anchorsPath)
	if _, _, err := rootAuthorityTrustFromEnv(); err == nil {
		t.Fatal("anchor owner key absent from trusted registry was accepted")
	}
	if err := os.Chmod(keysPath, 0o666); err != nil {
		t.Fatal(err)
	}
	if _, _, err := rootAuthorityTrustFromEnv(); err == nil || !strings.Contains(err.Error(), "non-group/world-writable") {
		t.Fatalf("group/world-writable trust file error = %v", err)
	}
}
