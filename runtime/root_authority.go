package per

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
)

const RootAuthorityStateKey = "prismatec:root-authority:v1"

const (
	RootAuthorityBootstrapCapability = "authority:bootstrap"
	RootAuthorityDelegateCapability  = "authority:delegate"
	RootAuthorityRevokeCapability    = "authority:revoke"
	RootAuthorityRotateCapability    = "authority:rotate"
)

// RootCapabilityDelegation is a persisted, RootCID-scoped capability grant.
// Its validity is expressed in entity versions, not wall-clock time, so every
// node evaluates expiry and revocation identically during recovery.
type RootCapabilityDelegation struct {
	ID                  string   `json:"id"`
	ActorID             string   `json:"actor_id"`
	PublicKey           string   `json:"public_key"`
	Capabilities        []string `json:"capabilities"`
	ValidFromVersion    uint64   `json:"valid_from_version"`
	ExpiresAfterVersion uint64   `json:"expires_after_version"`
	RevokedAtVersion    uint64   `json:"revoked_at_version,omitempty"`
}

// RootAuthorityState is the versioned authority state stored inside the PER entity.
type RootAuthorityState struct {
	SchemaVersion         uint8                      `json:"schema_version"`
	RootCID               RootCID                    `json:"root_cid"`
	OwnerActorID          string                     `json:"owner_actor_id"`
	OwnerPublicKey        string                     `json:"owner_public_key"`
	OwnerEpoch            uint64                     `json:"owner_epoch"`
	BootstrappedAtVersion uint64                     `json:"bootstrapped_at_version"`
	LegacyHeadHash        string                     `json:"legacy_head_hash,omitempty"`
	UpdatedAtVersion      uint64                     `json:"updated_at_version"`
	Delegations           []RootCapabilityDelegation `json:"delegations,omitempty"`
}

// RootAuthorityAnchor pins the initial owner bootstrap outside the entity history.
// It prevents a strict recovery from silently accepting a history truncated before
// the owner-authorized bootstrap record.
type RootAuthorityAnchor struct {
	RootCID               RootCID `json:"root_cid"`
	BootstrapVersion      uint64  `json:"bootstrap_version"`
	BootstrapEvidenceHash string  `json:"bootstrap_evidence_hash"`
	OwnerActorID          string  `json:"owner_actor_id"`
	OwnerPublicKey        string  `json:"owner_public_key"`
}

func NewRootAuthorityAnchor(root RootCID, evidence Evidence, authority RootAuthorityState) (RootAuthorityAnchor, error) {
	anchor := RootAuthorityAnchor{
		RootCID: root, BootstrapVersion: authority.BootstrappedAtVersion,
		BootstrapEvidenceHash: evidence.Hash, OwnerActorID: authority.OwnerActorID,
		OwnerPublicKey: authority.OwnerPublicKey,
	}
	if err := anchor.Validate(); err != nil || evidence.RootCID != root || evidence.AuthorizationDigest == "" ||
		evidence.ToVersion != authority.BootstrappedAtVersion || authority.RootCID != root ||
		authority.Validate() != nil {
		return RootAuthorityAnchor{}, ErrInvalidProposal
	}
	return anchor, nil
}

func verifyRootAuthorityAnchor(records []Record, anchor RootAuthorityAnchor) error {
	if err := anchor.Validate(); err != nil {
		return err
	}
	for _, record := range records {
		if record.Evidence.ToVersion != anchor.BootstrapVersion {
			continue
		}
		if record.Identity.RootCID != anchor.RootCID || record.Evidence.Hash != anchor.BootstrapEvidenceHash ||
			record.Authorization == nil || record.Authorization.Capability != RootAuthorityBootstrapCapability ||
			record.Authorization.ActorID != anchor.OwnerActorID {
			return ErrCorruptRecord
		}
		encoded, exists := record.Snapshot.values[RootAuthorityStateKey]
		if !exists {
			return ErrCorruptRecord
		}
		var authority RootAuthorityState
		if json.Unmarshal([]byte(encoded), &authority) != nil || authority.Validate() != nil ||
			authority.RootCID != anchor.RootCID || authority.BootstrappedAtVersion != anchor.BootstrapVersion ||
			authority.OwnerActorID != anchor.OwnerActorID || authority.OwnerPublicKey != anchor.OwnerPublicKey {
			return ErrCorruptRecord
		}
		return nil
	}
	return ErrCorruptRecord
}

func (anchor RootAuthorityAnchor) Validate() error {
	if anchor.RootCID == "" || anchor.BootstrapVersion == 0 || !validSHA256Hex(anchor.BootstrapEvidenceHash) ||
		strings.TrimSpace(anchor.OwnerActorID) == "" {
		return ErrInvalidConfig
	}
	key, err := hex.DecodeString(anchor.OwnerPublicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return ErrInvalidConfig
	}
	return nil
}

type TrustedActorKeyResolver interface {
	PublicKeyForActor(string) (ed25519.PublicKey, bool)
}

// BootstrapRootAuthorityOperation anchors the first owner key in the entity history.
// The key must already be pinned in the node authenticator configuration; a key
// supplied only by this operation is never trusted as its own authority.
type BootstrapRootAuthorityOperation struct {
	RootCID          RootCID
	EffectiveVersion uint64
	LegacyHeadHash   string
	OwnerActorID     string
	OwnerPublicKey   ed25519.PublicKey
}

func (o BootstrapRootAuthorityOperation) Apply(state *MutableState) error {
	if state == nil || o.RootCID == "" || o.EffectiveVersion == 0 || strings.TrimSpace(o.OwnerActorID) == "" || len(o.OwnerPublicKey) != ed25519.PublicKeySize {
		return ErrInvalidProposal
	}
	if _, exists := state.Value(RootAuthorityStateKey); exists {
		return ErrUnauthorized
	}
	rootState := RootAuthorityState{
		SchemaVersion: 1, RootCID: o.RootCID, OwnerActorID: o.OwnerActorID,
		OwnerPublicKey: hex.EncodeToString(o.OwnerPublicKey), OwnerEpoch: 1,
		BootstrappedAtVersion: o.EffectiveVersion, LegacyHeadHash: o.LegacyHeadHash,
		UpdatedAtVersion: o.EffectiveVersion,
		Delegations:      []RootCapabilityDelegation{},
	}
	return storeRootAuthorityState(state, rootState)
}

// GrantRootCapabilitiesOperation adds one bounded delegation. Authority-changing
// operations can only be issued by the current root owner.
type GrantRootCapabilitiesOperation struct {
	EffectiveVersion uint64
	Delegation       RootCapabilityDelegation
}

func (o GrantRootCapabilitiesOperation) Apply(state *MutableState) error {
	current, err := loadRootAuthorityState(state)
	if err != nil {
		return err
	}
	if o.EffectiveVersion <= current.UpdatedAtVersion {
		return ErrInvalidProposal
	}
	grant := o.Delegation
	grant.Capabilities = canonicalRootCapabilities(grant.Capabilities)
	if err := validateRootDelegation(grant); err != nil {
		return err
	}
	for _, existing := range current.Delegations {
		if existing.ID == grant.ID {
			return ErrInvalidProposal
		}
	}
	if grant.ValidFromVersion != o.EffectiveVersion {
		return ErrInvalidProposal
	}
	current.Delegations = append(current.Delegations, grant)
	current.UpdatedAtVersion = o.EffectiveVersion
	sort.Slice(current.Delegations, func(i, j int) bool { return current.Delegations[i].ID < current.Delegations[j].ID })
	return storeRootAuthorityState(state, current)
}

type RevokeRootCapabilitiesOperation struct {
	EffectiveVersion uint64
	DelegationID     string
}

func (o RevokeRootCapabilitiesOperation) Apply(state *MutableState) error {
	current, err := loadRootAuthorityState(state)
	if err != nil {
		return err
	}
	if o.EffectiveVersion <= current.UpdatedAtVersion {
		return ErrInvalidProposal
	}
	for i := range current.Delegations {
		if current.Delegations[i].ID == o.DelegationID && current.Delegations[i].RevokedAtVersion == 0 {
			current.Delegations[i].RevokedAtVersion = o.EffectiveVersion
			current.UpdatedAtVersion = o.EffectiveVersion
			return storeRootAuthorityState(state, current)
		}
	}
	return ErrInvalidProposal
}

type RotateRootAuthorityOperation struct {
	EffectiveVersion uint64
	OwnerActorID     string
	OwnerPublicKey   ed25519.PublicKey
}

func (o RotateRootAuthorityOperation) Apply(state *MutableState) error {
	current, err := loadRootAuthorityState(state)
	if err != nil {
		return err
	}
	if strings.TrimSpace(o.OwnerActorID) == "" || o.OwnerActorID == current.OwnerActorID || len(o.OwnerPublicKey) != ed25519.PublicKeySize || current.OwnerEpoch == ^uint64(0) || o.EffectiveVersion <= current.UpdatedAtVersion {
		return ErrInvalidProposal
	}
	current.OwnerActorID = o.OwnerActorID
	current.OwnerPublicKey = hex.EncodeToString(o.OwnerPublicKey)
	current.OwnerEpoch++
	current.UpdatedAtVersion = o.EffectiveVersion
	return storeRootAuthorityState(state, current)
}

func loadRootAuthorityState(state *MutableState) (RootAuthorityState, error) {
	if state == nil {
		return RootAuthorityState{}, ErrInvalidProposal
	}
	encoded, exists := state.Value(RootAuthorityStateKey)
	if !exists {
		return RootAuthorityState{}, ErrUnauthorized
	}
	var current RootAuthorityState
	if err := json.Unmarshal([]byte(encoded), &current); err != nil {
		return RootAuthorityState{}, ErrCorruptRecord
	}
	if err := current.Validate(); err != nil {
		return RootAuthorityState{}, err
	}
	return current, nil
}

func storeRootAuthorityState(state *MutableState, authority RootAuthorityState) error {
	encoded, err := json.Marshal(authority)
	if err != nil {
		return err
	}
	state.Set(RootAuthorityStateKey, string(encoded))
	return nil
}

func (authority RootAuthorityState) Validate() error {
	if authority.SchemaVersion != 1 || authority.RootCID == "" || strings.TrimSpace(authority.OwnerActorID) == "" ||
		authority.OwnerEpoch == 0 || authority.BootstrappedAtVersion == 0 || authority.BootstrappedAtVersion > authority.UpdatedAtVersion || authority.UpdatedAtVersion == 0 {
		return ErrCorruptRecord
	}
	if authority.BootstrappedAtVersion == 1 {
		if authority.LegacyHeadHash != "" {
			return ErrCorruptRecord
		}
	} else if !validSHA256Hex(authority.LegacyHeadHash) {
		return ErrCorruptRecord
	}
	ownerKey, err := hex.DecodeString(authority.OwnerPublicKey)
	if err != nil || len(ownerKey) != ed25519.PublicKeySize {
		return ErrCorruptRecord
	}
	seen := make(map[string]struct{}, len(authority.Delegations))
	lastID := ""
	for _, grant := range authority.Delegations {
		if err := validateRootDelegation(grant); err != nil || grant.ActorID == authority.OwnerActorID || grant.ValidFromVersion > authority.UpdatedAtVersion || (grant.RevokedAtVersion != 0 && grant.RevokedAtVersion > authority.UpdatedAtVersion) {
			return ErrCorruptRecord
		}
		if _, exists := seen[grant.ID]; exists || (lastID != "" && grant.ID < lastID) {
			return ErrCorruptRecord
		}
		seen[grant.ID] = struct{}{}
		lastID = grant.ID
	}
	return nil
}

func validateRootDelegation(grant RootCapabilityDelegation) error {
	if strings.TrimSpace(grant.ID) == "" || strings.TrimSpace(grant.ActorID) == "" ||
		grant.ValidFromVersion == 0 || grant.ExpiresAfterVersion <= grant.ValidFromVersion || len(grant.Capabilities) == 0 {
		return ErrInvalidProposal
	}
	key, err := hex.DecodeString(grant.PublicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return ErrInvalidProposal
	}
	canonical := canonicalRootCapabilities(grant.Capabilities)
	if len(canonical) != len(grant.Capabilities) {
		return ErrInvalidProposal
	}
	for i := range canonical {
		if canonical[i] != grant.Capabilities[i] || strings.HasPrefix(canonical[i], "authority:") {
			return ErrInvalidProposal
		}
	}
	if grant.RevokedAtVersion != 0 && grant.RevokedAtVersion < grant.ValidFromVersion {
		return ErrInvalidProposal
	}
	return nil
}

func canonicalRootCapabilities(values []string) []string {
	result := append([]string(nil), values...)
	for i := range result {
		result[i] = strings.TrimSpace(result[i])
	}
	sort.Strings(result)
	unique := result[:0]
	for _, value := range result {
		if value == "" || (len(unique) > 0 && unique[len(unique)-1] == value) {
			continue
		}
		unique = append(unique, value)
	}
	return unique
}

func trustedActorKey(authenticator Authenticator, actor string) (ed25519.PublicKey, bool) {
	resolver, ok := authenticator.(TrustedActorKeyResolver)
	if !ok {
		return nil, false
	}
	key, exists := resolver.PublicKeyForActor(actor)
	if !exists || len(key) != ed25519.PublicKeySize {
		return nil, false
	}
	return key, true
}

func rootAuthorityAllows(authority RootAuthorityState, actor, capability string, version uint64) bool {
	if actor == authority.OwnerActorID {
		return true
	}
	for _, grant := range authority.Delegations {
		if grant.ActorID != actor || version < grant.ValidFromVersion || version >= grant.ExpiresAfterVersion ||
			(grant.RevokedAtVersion != 0 && version >= grant.RevokedAtVersion) {
			continue
		}
		for _, allowed := range grant.Capabilities {
			if allowed == capability {
				return true
			}
		}
	}
	return false
}

func authorizeRootAuthorityRequest(root RootCID, version uint64, previousEvidence string, request TransitionRequest, before map[string]string, authenticator Authenticator) error {
	encoded, exists := before[RootAuthorityStateKey]
	if !exists || encoded == "" {
		operation, ok := request.Operation.(BootstrapRootAuthorityOperation)
		if !ok || request.ExpectedVersion != version || request.Capability != RootAuthorityBootstrapCapability ||
			request.ActorID != operation.OwnerActorID || operation.OwnerActorID == "" || operation.RootCID != root ||
			operation.EffectiveVersion != version+1 || operation.LegacyHeadHash != previousEvidence {
			return ErrUnauthorized
		}
		key, trusted := trustedActorKey(authenticator, operation.OwnerActorID)
		if !trusted || !bytes.Equal(key, operation.OwnerPublicKey) {
			return ErrUnauthorized
		}
		return nil
	}
	var authority RootAuthorityState
	if err := json.Unmarshal([]byte(encoded), &authority); err != nil || authority.Validate() != nil || authority.RootCID != root || authority.UpdatedAtVersion > version {
		return ErrCorruptRecord
	}
	trustedOwnerKey, ownerTrusted := trustedActorKey(authenticator, authority.OwnerActorID)
	if !ownerTrusted || !bytes.Equal(trustedOwnerKey, mustDecodeHex(authority.OwnerPublicKey)) {
		return ErrUnauthorized
	}
	key, trusted := trustedActorKey(authenticator, request.ActorID)
	if !trusted {
		return ErrUnauthorized
	}
	if request.ActorID == authority.OwnerActorID {
		ownerKey, _ := hex.DecodeString(authority.OwnerPublicKey)
		if !bytes.Equal(key, ownerKey) {
			return ErrUnauthorized
		}
	} else {
		matched := false
		for _, grant := range authority.Delegations {
			if grant.ActorID == request.ActorID {
				delegateKey, _ := hex.DecodeString(grant.PublicKey)
				if bytes.Equal(key, delegateKey) {
					matched = true
					break
				}
			}
		}
		if !matched || strings.HasPrefix(request.Capability, "authority:") || !rootAuthorityAllows(authority, request.ActorID, request.Capability, version) {
			return ErrUnauthorized
		}
	}
	switch request.Operation.(type) {
	case GrantRootCapabilitiesOperation:
		if operation, ok := request.Operation.(GrantRootCapabilitiesOperation); !ok || operation.EffectiveVersion != version+1 || operation.Delegation.ValidFromVersion != version+1 || request.ActorID != authority.OwnerActorID || request.Capability != RootAuthorityDelegateCapability {
			return ErrUnauthorized
		}
	case RevokeRootCapabilitiesOperation:
		if operation, ok := request.Operation.(RevokeRootCapabilitiesOperation); !ok || operation.EffectiveVersion != version+1 || request.ActorID != authority.OwnerActorID || request.Capability != RootAuthorityRevokeCapability {
			return ErrUnauthorized
		}
	case RotateRootAuthorityOperation:
		if operation, ok := request.Operation.(RotateRootAuthorityOperation); !ok || operation.EffectiveVersion != version+1 || request.ActorID != authority.OwnerActorID || request.Capability != RootAuthorityRotateCapability {
			return ErrUnauthorized
		}
	default:
		if strings.HasPrefix(request.Capability, "authority:") {
			return ErrUnauthorized
		}
	}
	return nil
}

func validateRootAuthorityMutation(root RootCID, version uint64, previousEvidence string, request TransitionRequest, before, after map[string]string, authenticator Authenticator) error {
	oldEncoded, oldExists := before[RootAuthorityStateKey]
	newEncoded, newExists := after[RootAuthorityStateKey]
	if !oldExists || oldEncoded == "" {
		operation, ok := request.Operation.(BootstrapRootAuthorityOperation)
		if !ok || !newExists || request.Capability != RootAuthorityBootstrapCapability || request.ActorID != operation.OwnerActorID || operation.RootCID != root || operation.EffectiveVersion != version+1 || operation.LegacyHeadHash != previousEvidence {
			return ErrUnauthorized
		}
		var next RootAuthorityState
		if json.Unmarshal([]byte(newEncoded), &next) != nil || next.Validate() != nil || next.RootCID != root ||
			next.OwnerActorID != operation.OwnerActorID || next.OwnerPublicKey != hex.EncodeToString(operation.OwnerPublicKey) ||
			next.OwnerEpoch != 1 || next.BootstrappedAtVersion != version+1 || next.LegacyHeadHash != previousEvidence || next.UpdatedAtVersion != version+1 || len(next.Delegations) != 0 {
			return ErrUnauthorized
		}
		return nil
	}
	if !newExists || newEncoded == "" {
		return ErrUnauthorized
	}
	var oldState, next RootAuthorityState
	if json.Unmarshal([]byte(oldEncoded), &oldState) != nil || oldState.Validate() != nil ||
		json.Unmarshal([]byte(newEncoded), &next) != nil || next.Validate() != nil || next.RootCID != root {
		return ErrCorruptRecord
	}
	switch operation := request.Operation.(type) {
	case GrantRootCapabilitiesOperation:
		if request.ActorID != oldState.OwnerActorID || request.Capability != RootAuthorityDelegateCapability ||
			next.OwnerActorID != oldState.OwnerActorID || next.OwnerPublicKey != oldState.OwnerPublicKey || next.OwnerEpoch != oldState.OwnerEpoch ||
			next.UpdatedAtVersion != version+1 || operation.EffectiveVersion != version+1 || len(next.Delegations) != len(oldState.Delegations)+1 {
			return ErrUnauthorized
		}
		key, ok := trustedActorKey(authenticator, operation.Delegation.ActorID)
		if !ok || !bytes.Equal(key, mustDecodeHex(operation.Delegation.PublicKey)) {
			return ErrUnauthorized
		}
		expectedGrant := operation.Delegation
		expectedGrant.Capabilities = canonicalRootCapabilities(expectedGrant.Capabilities)
		found := false
		for _, grant := range next.Delegations {
			if grant.ID == expectedGrant.ID && sameRootDelegation(grant, expectedGrant) {
				found = true
			}
		}
		if !found || operation.Delegation.ValidFromVersion != version+1 || !preservesRootDelegationsExcept(oldState.Delegations, next.Delegations, operation.Delegation.ID) {
			return ErrUnauthorized
		}
	case RevokeRootCapabilitiesOperation:
		if request.ActorID != oldState.OwnerActorID || request.Capability != RootAuthorityRevokeCapability ||
			next.OwnerActorID != oldState.OwnerActorID || next.OwnerPublicKey != oldState.OwnerPublicKey || next.OwnerEpoch != oldState.OwnerEpoch ||
			next.UpdatedAtVersion != version+1 || operation.EffectiveVersion != version+1 || len(next.Delegations) != len(oldState.Delegations) {
			return ErrUnauthorized
		}
		found := false
		for _, grant := range next.Delegations {
			if grant.ID == operation.DelegationID && grant.RevokedAtVersion == version+1 {
				found = true
			}
		}
		if !found || !preservesRootDelegationsExcept(oldState.Delegations, next.Delegations, operation.DelegationID) {
			return ErrUnauthorized
		}
	case RotateRootAuthorityOperation:
		if request.ActorID != oldState.OwnerActorID || request.Capability != RootAuthorityRotateCapability ||
			next.OwnerActorID != operation.OwnerActorID || next.OwnerPublicKey != hex.EncodeToString(operation.OwnerPublicKey) ||
			next.OwnerEpoch != oldState.OwnerEpoch+1 || next.UpdatedAtVersion != version+1 || operation.EffectiveVersion != version+1 ||
			!sameRootDelegations(oldState.Delegations, next.Delegations) {
			return ErrUnauthorized
		}
		key, ok := trustedActorKey(authenticator, operation.OwnerActorID)
		if !ok || !bytes.Equal(key, operation.OwnerPublicKey) {
			return ErrUnauthorized
		}
	default:
		if !bytes.Equal([]byte(oldEncoded), []byte(newEncoded)) {
			return ErrUnauthorized
		}
	}
	return nil
}

func verifyRootAuthorityRecord(root RootCID, version uint64, previous map[string]string, record Record, authenticator Authenticator) error {
	oldEncoded, oldExists := previous[RootAuthorityStateKey]
	newEncoded, newExists := record.Snapshot.values[RootAuthorityStateKey]
	proof := record.Authorization
	if !oldExists || oldEncoded == "" {
		if !newExists || newEncoded == "" {
			if proof == nil && record.Evidence.AuthorizationDigest != "" {
				return ErrCorruptRecord
			}
			return nil
		}
		if proof == nil || proof.Capability != RootAuthorityBootstrapCapability || proof.ActorID == "" {
			return ErrCorruptRecord
		}
		var next RootAuthorityState
		if json.Unmarshal([]byte(newEncoded), &next) != nil || next.Validate() != nil || next.RootCID != root ||
			next.OwnerActorID != proof.ActorID || next.UpdatedAtVersion != version || next.BootstrappedAtVersion != version || next.LegacyHeadHash != record.Evidence.PreviousHash || next.OwnerEpoch != 1 || len(next.Delegations) != 0 {
			return ErrCorruptRecord
		}
		key, ok := trustedActorKey(authenticator, next.OwnerActorID)
		if !ok || !bytes.Equal(key, mustDecodeHex(next.OwnerPublicKey)) {
			return ErrUnauthorized
		}
		return nil
	}
	if proof == nil {
		return ErrCorruptRecord
	}
	if !newExists || newEncoded == "" {
		return ErrCorruptRecord
	}
	var oldState, next RootAuthorityState
	if json.Unmarshal([]byte(oldEncoded), &oldState) != nil || oldState.Validate() != nil ||
		json.Unmarshal([]byte(newEncoded), &next) != nil || next.Validate() != nil || next.RootCID != root {
		return ErrCorruptRecord
	}
	trustedOldOwnerKey, oldOwnerTrusted := trustedActorKey(authenticator, oldState.OwnerActorID)
	if !oldOwnerTrusted || !bytes.Equal(trustedOldOwnerKey, mustDecodeHex(oldState.OwnerPublicKey)) {
		return ErrUnauthorized
	}
	if bytes.Equal([]byte(oldEncoded), []byte(newEncoded)) {
		if oldState.UpdatedAtVersion > version-1 || next.UpdatedAtVersion != oldState.UpdatedAtVersion {
			return ErrCorruptRecord
		}
		key, ok := trustedActorKey(authenticator, proof.ActorID)
		if !ok {
			return ErrUnauthorized
		}
		if proof.ActorID == oldState.OwnerActorID {
			if !bytes.Equal(key, mustDecodeHex(oldState.OwnerPublicKey)) || strings.HasPrefix(proof.Capability, "authority:") {
				return ErrUnauthorized
			}
			return nil
		}
		for _, grant := range oldState.Delegations {
			if grant.ActorID == proof.ActorID && bytes.Equal(key, mustDecodeHex(grant.PublicKey)) &&
				rootAuthorityAllows(oldState, proof.ActorID, proof.Capability, version-1) {
				return nil
			}
		}
		return ErrUnauthorized
	}
	if oldState.UpdatedAtVersion > version-1 || proof.ActorID != oldState.OwnerActorID || next.UpdatedAtVersion != version {
		return ErrUnauthorized
	}
	oldOwnerKey := mustDecodeHex(oldState.OwnerPublicKey)
	if next.OwnerActorID != oldState.OwnerActorID || next.OwnerPublicKey != oldState.OwnerPublicKey {
		newKey, ok := trustedActorKey(authenticator, next.OwnerActorID)
		if !ok || !bytes.Equal(newKey, mustDecodeHex(next.OwnerPublicKey)) || next.OwnerEpoch != oldState.OwnerEpoch+1 ||
			proof.Capability != RootAuthorityRotateCapability || !sameRootDelegations(oldState.Delegations, next.Delegations) || len(oldOwnerKey) != ed25519.PublicKeySize {
			return ErrUnauthorized
		}
		return nil
	}
	if proof.Capability == RootAuthorityDelegateCapability && len(next.Delegations) == len(oldState.Delegations)+1 {
		for _, grant := range next.Delegations {
			if !hasRootDelegation(oldState.Delegations, grant.ID) {
				key, ok := trustedActorKey(authenticator, grant.ActorID)
				if !ok || !bytes.Equal(key, mustDecodeHex(grant.PublicKey)) || grant.ValidFromVersion != version || grant.ExpiresAfterVersion <= version ||
					!preservesRootDelegationsExcept(oldState.Delegations, next.Delegations, grant.ID) {
					return ErrUnauthorized
				}
				return nil
			}
		}
	}
	if proof.Capability == RootAuthorityRevokeCapability && len(next.Delegations) == len(oldState.Delegations) {
		for _, grant := range next.Delegations {
			for _, oldGrant := range oldState.Delegations {
				if grant.ID == oldGrant.ID && oldGrant.RevokedAtVersion == 0 && grant.RevokedAtVersion == version &&
					preservesRootDelegationsExcept(oldState.Delegations, next.Delegations, grant.ID) {
					return nil
				}
			}
		}
	}
	return ErrUnauthorized
}

func sameRootDelegations(a, b []RootCapabilityDelegation) bool {
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	return bytes.Equal(left, right)
}

func hasRootDelegation(values []RootCapabilityDelegation, id string) bool {
	for _, value := range values {
		if value.ID == id {
			return true
		}
	}
	return false
}

func mustDecodeHex(value string) []byte {
	decoded, _ := hex.DecodeString(value)
	return decoded
}
func sameRootDelegation(a, b RootCapabilityDelegation) bool {
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	return bytes.Equal(left, right)
}

func preservesRootDelegationsExcept(before, after []RootCapabilityDelegation, exceptID string) bool {
	if len(after) != len(before)+1 && len(after) != len(before) {
		return false
	}
	for _, prior := range before {
		found := false
		for _, current := range after {
			if current.ID != prior.ID {
				continue
			}
			if current.ID == exceptID {
				if current.ActorID != prior.ActorID || current.PublicKey != prior.PublicKey ||
					!sameStringSlice(current.Capabilities, prior.Capabilities) ||
					current.ValidFromVersion != prior.ValidFromVersion ||
					current.ExpiresAfterVersion != prior.ExpiresAfterVersion {
					return false
				}
			} else if !sameRootDelegation(current, prior) {
				return false
			}
			found = true
			break
		}
		if !found {
			return false
		}
	}
	return true
}

func sameStringSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
