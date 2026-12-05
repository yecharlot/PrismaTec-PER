package per

import (
    "context"
    "fmt"
    "sync"
)

type pendingTransition struct {
    record Record
    actorID string
    capability string
    expectedVersion uint64
}

type Entity struct {
    mu sync.Mutex
    identity Identity
    authority Authority
    state map[string]string
    version uint64
    previousEvidence string
    history []Evidence
    transitionIDs map[string]struct{}
    pending *pendingTransition
    authenticator Authenticator
    persister Persister
    replicator Replicator
    custodyProtocol CustodyProtocol
    custodyRelinquished bool
    invariants []Invariant
	contentStore ContentBlockStore
	contentManifestCID ContentManifestCID
}

func NewEntity(config Config) (*Entity, error) {
    if config.Identity.RootCID == "" || config.Identity.NodeID == "" || config.Authenticator == nil || config.Persister == nil || config.Replicator == nil || config.Authority.OwnerID == "" {
        return nil, ErrInvalidConfig
    }
    if reader, ok := config.Persister.(RecordReader); ok {
        existing, err := reader.Load(context.Background(), config.Identity.RootCID)
        if err != nil { return nil, fmt.Errorf("per: inspect existing journal: %w", err) }
        if len(existing) != 0 { return nil, fmt.Errorf("per: entity journal already exists; use RecoverEntity") }
    }
    state := clone(config.Initial)
    initial := Snapshot{Version:0, values:clone(state)}
    for _, invariant := range config.Invariants {
        if err := invariant(initial); err != nil { return nil, fmt.Errorf("per: invalid initial state: %w", err) }
    }
    var initialManifestCID ContentManifestCID
	if config.ContentStore != nil {
		manifest, manifestErr := NewContentManifest(config.Identity.RootCID, 0, []ContentEntry{})
		if manifestErr != nil { return nil, manifestErr }
		initialManifestCID, manifestErr = persistContentManifest(context.Background(), config.ContentStore, manifest)
		if manifestErr != nil { return nil, fmt.Errorf("per: persist genesis content manifest: %w", manifestErr) }
		initial.ContentManifestCID = initialManifestCID
	}
	genesis, err := makeGenesis(config.Identity, config.Authority, initial, initialManifestCID)
    if err != nil { return nil, fmt.Errorf("per: create genesis: %w", err) }
    if err := config.Persister.Persist(context.Background(), genesis); err != nil {
        return nil, fmt.Errorf("per: persist genesis: %w", err)
    }
    if err := config.Replicator.Replicate(context.Background(), genesis); err != nil {
        return nil, fmt.Errorf("per: replicate genesis: %w", err)
    }
    return &Entity{
        identity:config.Identity, authority:config.Authority, state:state,
        authenticator:config.Authenticator, persister:config.Persister, replicator:config.Replicator,
        custodyProtocol:config.CustodyProtocol, invariants:append([]Invariant(nil), config.Invariants...),
		contentStore:config.ContentStore, contentManifestCID:initialManifestCID, transitionIDs:map[string]struct{}{"GENESIS":{}},
        previousEvidence:genesis.Evidence.Hash,
    }, nil
}

// RecoverEntity reconstructs memory and authority from the verified journal.
// The process performing recovery does not supply or acquire the entity's authority.
func RecoverEntity(ctx context.Context, config Config, reader RecordReader) (*Entity, error) {
    if config.Identity.RootCID == "" || config.Identity.NodeID == "" || config.Authenticator == nil || config.Persister == nil || config.Replicator == nil || reader == nil {
        return nil, ErrInvalidConfig
    }
    records, err := reader.Load(ctx, config.Identity.RootCID)
    if err != nil { return nil, fmt.Errorf("per: load entity journal: %w", err) }
    if len(records) == 0 || !records[0].Genesis { return nil, ErrInvalidJournal }
    genesis := records[0]
    requestedNodeID := config.Identity.NodeID
    if genesis.Identity.RootCID != config.Identity.RootCID {
        return nil, ErrIdentityMismatch
    }
    // Journals created before authority snapshots existed remain recoverable when
    // the caller supplies the exact genesis authority. New journals are self-describing.
    legacyAuthority := genesis.Authority.OwnerID == ""
    authority := config.Authority
    if !legacyAuthority {
        authority, err = authorityFromSnapshot(genesis.Authority)
        if err != nil { return nil, err }
    } else if authority.OwnerID == "" {
        return nil, ErrAuthorityMismatch
    }
    authorityHash, err := authority.digest()
    if err != nil || authorityHash != genesis.AuthorityHash { return nil, ErrAuthorityMismatch }
    if !legacyAuthority && config.Authority.OwnerID != "" {
        suppliedHash, digestErr := config.Authority.digest()
        if digestErr != nil || suppliedHash != authorityHash { return nil, ErrAuthorityMismatch }
    }
    if err := verifyRecord(genesis, "", 0, true); err != nil { return nil, err }
	if genesis.Evidence.ContentManifestCID != "" {
		if config.ContentStore == nil { return nil, ErrInvalidConfig }
		if _, err := loadVerifiedContentManifest(ctx, config.ContentStore, genesis.Identity.RootCID, 0, genesis.Evidence.ContentManifestCID); err != nil { return nil, err }
	}
    for _, invariant := range config.Invariants {
        if err := invariant(genesis.Snapshot); err != nil { return nil, fmt.Errorf("%w: genesis invariant: %v", ErrInvalidJournal, err) }
    }
    entity := &Entity{
        identity:Identity{RootCID:genesis.Identity.RootCID, NodeID:genesis.Identity.NodeID, PeerID:config.Identity.PeerID}, authority:authority, state:genesis.Snapshot.Data(),
        version:0, previousEvidence:genesis.Evidence.Hash, authenticator:config.Authenticator,
        persister:config.Persister, replicator:config.Replicator,
        custodyProtocol:config.CustodyProtocol, invariants:append([]Invariant(nil), config.Invariants...),
		contentStore:config.ContentStore, contentManifestCID:genesis.Evidence.ContentManifestCID,
		transitionIDs:map[string]struct{}{"GENESIS":{}},
    }
    custodyTransferred := false
    for _, record := range records[1:] {
        if record.Genesis || record.Identity.RootCID != entity.identity.RootCID {
            return nil, ErrInvalidJournal
        }
        acceptance := record.Evidence.Custody
        if acceptance == nil {
            if record.Identity.NodeID != entity.identity.NodeID { return nil, ErrInvalidJournal }
        } else {
            custodyTransferred = true
            offer := acceptance.Offer
            previousSnapshot := Snapshot{Version:entity.version, values:clone(entity.state)}
            previousStateHash, hashErr := stateHash(previousSnapshot)
            if hashErr != nil { return nil, ErrInvalidJournal }
            previousAuthorityHash, hashErr := entity.authority.digest()
            if hashErr != nil { return nil, ErrInvalidJournal }
            if offer.RootCID != entity.identity.RootCID || offer.FromNodeID != entity.identity.NodeID ||
                offer.ToNodeID == "" || offer.ToNodeID == entity.identity.NodeID ||
                offer.ToNodeID != record.Identity.NodeID || offer.TransitionID != record.Evidence.TransitionID ||
                offer.ExpectedVersion != entity.version || offer.PreviousEvidenceHash != entity.previousEvidence ||
                offer.StateHash != previousStateHash || offer.AuthorityHash != previousAuthorityHash ||
                record.Evidence.ActorID != entity.authority.OwnerID ||
                record.Evidence.Capability != CustodyTransferCapability ||
                !entity.authority.allows(record.Evidence.ActorID, CustodyTransferCapability) {
                return nil, ErrInvalidJournal
            }
            if err := validateAcceptance(ctx, entity.custodyProtocol, offer, *acceptance); err != nil {
                return nil, fmt.Errorf("%w: %v", ErrInvalidJournal, err)
            }
        }
        nextAuthority := entity.authority
        if legacyAuthority {
            // Legacy records contain only a static authority fingerprint. They cannot
            // express governance mutations, but can be verified without data migration.
            nextHash, digestErr := nextAuthority.digest()
            if digestErr != nil || nextHash != record.AuthorityHash { return nil, ErrInvalidJournal }
        } else {
            nextAuthority, err = authorityFromSnapshot(record.Authority)
            if err != nil { return nil, err }
            nextHash, digestErr := nextAuthority.digest()
            if digestErr != nil || nextHash != record.AuthorityHash { return nil, ErrInvalidJournal }
            if !validAuthorityEvolution(entity.authority, nextAuthority, record.Evidence) { return nil, ErrInvalidJournal }
        }
        if err := verifyRecord(record, entity.previousEvidence, entity.version, false); err != nil { return nil, err }
        if entity.contentManifestCID != "" && record.Evidence.ContentManifestCID == "" { return nil, ErrInvalidJournal }
        if record.Evidence.ContentManifestCID != "" {
            if config.ContentStore == nil { return nil, ErrInvalidConfig }
            if _, err := loadVerifiedContentManifest(ctx, config.ContentStore, record.Identity.RootCID, record.Snapshot.Version, record.Evidence.ContentManifestCID); err != nil { return nil, err }
        }
		if entity.contentManifestCID != "" && record.Evidence.ContentManifestCID == "" { return nil, ErrInvalidJournal }
		if record.Evidence.ContentManifestCID != "" {
			if config.ContentStore == nil { return nil, ErrInvalidConfig }
			if _, err := loadVerifiedContentManifest(ctx, config.ContentStore, record.Identity.RootCID, record.Snapshot.Version, record.Evidence.ContentManifestCID); err != nil { return nil, err }
		}
        for _, invariant := range entity.invariants {
            if err := invariant(record.Snapshot); err != nil { return nil, fmt.Errorf("%w: recovered invariant: %v", ErrInvalidJournal, err) }
        }
        id := record.Evidence.TransitionID
        if id == "" { return nil, ErrInvalidJournal }
        if _, exists := entity.transitionIDs[id]; exists { return nil, ErrInvalidJournal }
        entity.transitionIDs[id] = struct{}{}
        entity.state = record.Snapshot.Data()
        entity.contentManifestCID = record.Evidence.ContentManifestCID
        entity.version = record.Snapshot.Version
        entity.previousEvidence = record.Evidence.Hash
        entity.history = append(entity.history, record.Evidence)
        entity.authority = nextAuthority
        entity.identity.NodeID = record.Identity.NodeID
    }
    if entity.identity.NodeID != requestedNodeID { return nil, ErrIdentityMismatch }
    if custodyTransferred {
        verifier, ok := config.CustodyProtocol.(LocalCustodianVerifier)
        var identityErr error
        if !ok {
            identityErr = ErrCustodyIdentityMismatch
        } else {
            identityErr = verifier.VerifyLocalCustodian(requestedNodeID)
        }
        if identityErr != nil {
            // A previous custodian may recover only to flush the durable outbox.
            // It is returned permanently read-only and cannot activate as current owner.
            if !config.AllowCustodyRelay {
                return nil, fmt.Errorf("%w: %v", ErrCustodyIdentityMismatch, identityErr)
            }
            if _, ok := config.Replicator.(DurableReconciler); !ok {
                return nil, fmt.Errorf("%w: custody relay requires a DurableReconciler: %v", ErrCustodyIdentityMismatch, identityErr)
            }
            entity.custodyRelinquished = true
        }
    }
    // ES: La historia local es la fuente de verdad para reconstruir el outbox.
    // EN: The local journal is the source of truth for rebuilding the outbox.
    if reconciler, ok := config.Replicator.(Reconciler); ok {
        if err := reconciler.Reconcile(ctx, records); err != nil {
            return nil, fmt.Errorf("per: reconcile replication outbox: %w", err)
        }
    }
    return entity, nil
}

func validAuthorityEvolution(previous, next Authority, evidence Evidence) bool {
    if previous.OwnerID != next.OwnerID { return false }
    before, after := previous.snapshot(), next.snapshot()
    changedActor, changedCapability, changes := "", "", 0
    actors := make(map[string]bool)
    for actor := range before.Grants { actors[actor] = true }
    for actor := range after.Grants { actors[actor] = true }
    for actor := range actors {
        capabilities := make(map[string]bool)
        for capability := range previous.grants[actor] { capabilities[capability] = true }
        for capability := range next.grants[actor] { capabilities[capability] = true }
        for capability := range capabilities {
            if previous.grants[actor][capability] != next.grants[actor][capability] {
                changes++
                changedActor, changedCapability = actor, capability
            }
        }
    }
    if changes == 0 { return evidence.AuthorityHash == mustAuthorityDigest(previous) }
    return changes == 1 && evidence.ActorID == previous.OwnerID &&
        evidence.Capability == AuthorityManageCapability && changedActor != "" && changedCapability != ""
}

func mustAuthorityDigest(authority Authority) string {
    digest, _ := authority.digest()
    return digest
}

func verifyRecord(record Record, previous string, version uint64, genesis bool) error {
    e := record.Evidence
    if e.RootCID != record.Identity.RootCID || e.NodeID != record.Identity.NodeID || e.AuthorityHash != record.AuthorityHash ||
        e.FromVersion != version || e.PreviousHash != previous {
        return ErrInvalidJournal
    }
    if genesis {
        if e.TransitionID != "GENESIS" || e.ToVersion != 0 || record.Snapshot.Version != 0 || !record.Genesis {
            return ErrInvalidJournal
        }
    } else if e.TransitionID == "" || e.ToVersion != version+1 || record.Snapshot.Version != e.ToVersion {
        return ErrInvalidJournal
    }
    stateDigest, err := stateHash(record.Snapshot)
    if err != nil || stateDigest != e.StateHash { return ErrInvalidJournal }
    if record.Snapshot.ContentManifestCID != e.ContentManifestCID { return ErrInvalidJournal }
    if e.ContentManifestCID != "" && !validRawSHA256CID(string(e.ContentManifestCID)) { return ErrInvalidJournal }
    expected, err := evidenceHash(e)
    if err != nil || expected != e.Hash { return ErrInvalidJournal }
    return nil
}

func (e *Entity) Snapshot() Snapshot {
    e.mu.Lock()
    defer e.mu.Unlock()
    return Snapshot{Version:e.version, ContentManifestCID:e.contentManifestCID, values:clone(e.state)}
}

func (e *Entity) ContentManifestCID() ContentManifestCID {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.contentManifestCID
}

func (e *Entity) ContentManifestCID() ContentManifestCID {
    e.mu.Lock()
    defer e.mu.Unlock()
    return e.contentManifestCID
}

func (e *Entity) Identity() Identity {
    e.mu.Lock()
    defer e.mu.Unlock()
    return e.identity
}

func (e *Entity) History() []Evidence {
    e.mu.Lock()
    defer e.mu.Unlock()
    return append([]Evidence(nil), e.history...)
}

// AuthoritySnapshot returns a defensive, canonical view of current grants.
func (e *Entity) AuthoritySnapshot() map[string][]string {
    e.mu.Lock()
    defer e.mu.Unlock()
    snapshot := e.authority.snapshot()
    result := make(map[string][]string, len(snapshot.Grants))
    for actor, capabilities := range snapshot.Grants {
        result[actor] = append([]string(nil), capabilities...)
    }
    return result
}
