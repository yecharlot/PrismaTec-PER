package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const maxAuthorityConfigBytes = 1 << 20

func rootAuthorityTrustFromEnv() (per.TransitionProofAuthenticator, map[string]per.RootAuthorityAnchor, error) {
	keysPath := strings.TrimSpace(os.Getenv("PER_TRANSITION_TRUSTED_KEYS_FILE"))
	anchorsPath := strings.TrimSpace(os.Getenv("PER_ROOT_AUTHORITY_ANCHORS_FILE"))
	if keysPath == "" && anchorsPath == "" {
		return nil, nil, nil
	}
	if keysPath == "" || anchorsPath == "" {
		return nil, nil, fmt.Errorf("PER_TRANSITION_TRUSTED_KEYS_FILE and PER_ROOT_AUTHORITY_ANCHORS_FILE must be configured together")
	}
	keysJSON, err := readAuthorityConfigFile(keysPath)
	if err != nil {
		return nil, nil, fmt.Errorf("read trusted transition keys: %w", err)
	}
	var encodedKeys map[string]string
	if err := json.Unmarshal(keysJSON, &encodedKeys); err != nil || len(encodedKeys) == 0 {
		return nil, nil, fmt.Errorf("trusted transition keys file must be a non-empty JSON object of actor IDs to Ed25519 public keys")
	}
	keys := make(map[string]ed25519.PublicKey, len(encodedKeys))
	for actorID, encoded := range encodedKeys {
		actorID = strings.TrimSpace(actorID)
		decoded, err := hex.DecodeString(strings.TrimSpace(encoded))
		if actorID == "" || actorID != strings.TrimSpace(actorID) || err != nil || len(decoded) != ed25519.PublicKeySize {
			return nil, nil, fmt.Errorf("invalid Ed25519 public key for actor %q", actorID)
		}
		keys[actorID] = ed25519.PublicKey(decoded)
	}
	authenticator, err := per.NewEd25519TransitionAuthenticator(keys)
	if err != nil {
		return nil, nil, fmt.Errorf("create trusted transition authenticator: %w", err)
	}

	anchorsJSON, err := readAuthorityConfigFile(anchorsPath)
	if err != nil {
		return nil, nil, fmt.Errorf("read RootCID authority anchors: %w", err)
	}
	var anchors map[string]per.RootAuthorityAnchor
	if err := json.Unmarshal(anchorsJSON, &anchors); err != nil || len(anchors) == 0 {
		return nil, nil, fmt.Errorf("RootCID authority anchors file must be a non-empty JSON object of RootCIDs to anchors")
	}
	for root, anchor := range anchors {
		if root == "" || root != strings.TrimSpace(root) || anchor.Validate() != nil || anchor.RootCID != per.RootCID(root) {
			return nil, nil, fmt.Errorf("invalid RootCID authority anchor for %q", root)
		}
		trustedOwnerKey, exists := keys[anchor.OwnerActorID]
		anchorOwnerKey, decodeErr := hex.DecodeString(anchor.OwnerPublicKey)
		if !exists || decodeErr != nil || !bytes.Equal(trustedOwnerKey, anchorOwnerKey) {
			return nil, nil, fmt.Errorf("bootstrap owner key for RootCID %q is not present in the trusted actor-key registry", root)
		}
	}
	return authenticator, anchors, nil
}

func readAuthorityConfigFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o022 != 0 || info.Size() <= 0 || info.Size() > maxAuthorityConfigBytes {
		return nil, fmt.Errorf("configuration file must be a non-group/world-writable regular file between 1 byte and %d bytes", maxAuthorityConfigBytes)
	}
	return os.ReadFile(path)
}
