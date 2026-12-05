package per

import (
    "context"
    "fmt"
)

type TransitionOperation interface{ Apply(*MutableState) error }

type TransitionRequest struct {
    ID string
    ActorID string
    Capability string
    ExpectedVersion uint64
    Operation TransitionOperation
}

type Invariant func(Snapshot) error

type Config struct {
    Identity Identity
    Authority Authority
    Initial map[string]string
    Authenticator Authenticator
    Persister Persister
    Replicator Replicator
    CustodyProtocol CustodyProtocol
    AllowCustodyRelay bool
    Invariants []Invariant
	ContentStore ContentBlockStore
}

func (e *Entity) RequestTransition(ctx context.Context, request TransitionRequest) (Evidence, error) {
    if request.ID == "" || request.ActorID == "" || request.Capability == "" || request.Operation == nil {
        return Evidence{}, ErrInvalidProposal
    }
    if bound, ok := request.Operation.(interface{ ExpectedEntityVersion() (uint64, bool) }); ok {
        version, isBound := bound.ExpectedEntityVersion()
        if isBound && version != request.ExpectedVersion { return Evidence{}, ErrStaleVersion }
    }
    e.mu.Lock()
    defer e.mu.Unlock()
    if e.custodyRelinquished { return Evidence{}, ErrCustodyRelinquished }
    if e.pending != nil {
        pending := e.pending
        if request.ID != pending.record.Evidence.TransitionID ||
            request.ActorID != pending.actorID || request.Capability != pending.capability ||
            request.ExpectedVersion != pending.expectedVersion {
            return Evidence{}, ErrPendingTransition
        }
        if err := e.authenticator.Authenticate(ctx, request.ActorID); err != nil {
            return Evidence{}, fmt.Errorf("per: retry actor authentication: %w", err)
        }
        if acceptance := pending.record.Evidence.Custody; acceptance != nil {
            if err := validateAcceptance(ctx, e.custodyProtocol, acceptance.Offer, *acceptance); err != nil {
                return Evidence{}, fmt.Errorf("per: retry custody acceptance verification: %w", err)
            }
        }
        if err := e.replicator.Replicate(ctx, pending.record); err != nil {
            return Evidence{}, fmt.Errorf("per: retry pending replication: %w", err)
        }
        e.commit(pending.record)
        return pending.record.Evidence, nil
    }
    if _, exists := e.transitionIDs[request.ID]; exists { return Evidence{}, ErrDuplicateTransition }
    if err := e.authenticator.Authenticate(ctx, request.ActorID); err != nil {
        return Evidence{}, fmt.Errorf("per: actor authentication: %w", err)
    }
    if request.ExpectedVersion != e.version { return Evidence{}, ErrStaleVersion }
    if e.version == ^uint64(0) { return Evidence{}, ErrVersionExhausted }

    nextAuthority := e.authority
    nextIdentity := e.identity
    var custodyAcceptance *CustodyAcceptance
    if transfer, ok := request.Operation.(interface{ DestinationNode() NodeID }); ok {
        destination := transfer.DestinationNode()
        if request.ActorID != e.authority.OwnerID || request.Capability != CustodyTransferCapability ||
            !e.authority.allows(request.ActorID, request.Capability) {
            return Evidence{}, ErrUnauthorized
        }
        if destination == "" || destination == e.identity.NodeID { return Evidence{}, ErrInvalidCustodyTransfer }
        if e.custodyProtocol == nil { return Evidence{}, ErrCustodyProtocolRequired }
        currentSnapshot := Snapshot{Version:e.version, values:clone(e.state)}
        currentStateHash, err := stateHash(currentSnapshot)
        if err != nil { return Evidence{}, err }
        currentAuthorityHash, err := e.authority.digest()
        if err != nil { return Evidence{}, err }
        offer, err := newCustodyOffer(e.identity.RootCID, e.identity.NodeID, destination,
            request.ID, e.version, e.previousEvidence, currentStateHash, currentAuthorityHash)
        if err != nil { return Evidence{}, err }
        acceptance, err := e.custodyProtocol.RequestAcceptance(ctx, offer)
        if err != nil { return Evidence{}, fmt.Errorf("per: request destination acceptance: %w", err) }
        if err := validateAcceptance(ctx, e.custodyProtocol, offer, acceptance); err != nil {
            return Evidence{}, fmt.Errorf("per: verify destination acceptance: %w", err)
        }
        custodyAcceptance = &acceptance
        nextIdentity.NodeID = destination
    } else if mutation, ok := request.Operation.(AuthorityMutation); ok {
        // Only the entity's current owner may govern grants or revocations.
        if request.ActorID != e.authority.OwnerID || request.Capability != AuthorityManageCapability {
            return Evidence{}, ErrUnauthorized
        }
        var err error
        nextAuthority, err = mutation.ApplyAuthority(e.authority)
        if err != nil { return Evidence{}, fmt.Errorf("per: authority mutation: %w", err) }
    } else if !e.authority.allows(request.ActorID, request.Capability) {
        return Evidence{}, ErrUnauthorized
    }

    draft := &MutableState{values:clone(e.state)}
    if err := request.Operation.Apply(draft); err != nil {
        return Evidence{}, fmt.Errorf("per: execute transition: %w", err)
    }
    next := Snapshot{Version:e.version+1, values:clone(draft.values)}
	var nextManifestCID ContentManifestCID
	manifestOperation, hasManifestOperation := request.Operation.(interface{ ManifestForTransition() ContentManifest })
	if e.contentStore != nil {
		var manifest ContentManifest
		if hasManifestOperation {
			manifest = manifestOperation.ManifestForTransition()
		} else {
			var entries []ContentEntry
			if e.contentManifestCID != "" {
				current, loadErr := loadVerifiedContentManifest(ctx, e.contentStore, e.identity.RootCID, e.version, e.contentManifestCID)
				if loadErr != nil { return Evidence{}, loadErr }
				entries = current.Entries
			}
			var buildErr error
			manifest, buildErr = NewContentManifest(e.identity.RootCID, next.Version, entries)
			if buildErr != nil { return Evidence{}, buildErr }
		}
		if manifest.RootCID != e.identity.RootCID || manifest.EntityVersion != next.Version { return Evidence{}, ErrInvalidContentManifest }
		var persistErr error
		nextManifestCID, persistErr = persistContentManifest(ctx, e.contentStore, manifest)
		if persistErr != nil { return Evidence{}, fmt.Errorf("per: persist transition content manifest: %w", persistErr) }
	} else if hasManifestOperation {
		return Evidence{}, ErrContentStoreRequired
	}
	next.ContentManifestCID = nextManifestCID
    for _, invariant := range e.invariants {
        if err := invariant(next); err != nil { return Evidence{}, fmt.Errorf("per: invariant rejected transition: %w", err) }
    }
    authorityHash, err := nextAuthority.digest()
    if err != nil { return Evidence{}, err }
    evidence, err := makeEvidence(e.identity.RootCID, request, nextIdentity, authorityHash, e.version, next, e.previousEvidence)
    if err != nil { return Evidence{}, fmt.Errorf("per: create causal evidence: %w", err) }
    evidence.Custody = custodyAcceptance
    evidence.ContentManifestCID = nextManifestCID
    evidence.Hash, err = evidenceHash(evidence)
    if err != nil { return Evidence{}, fmt.Errorf("per: hash causal evidence: %w", err) }
    if !validAuthorityEvolution(e.authority, nextAuthority, evidence) {
        return Evidence{}, ErrInvalidAuthorityMutation
    }
    record := Record{
        Identity:nextIdentity, Snapshot:next, Authority:nextAuthority.snapshot(),
        AuthorityHash:authorityHash, Evidence:evidence,
    }
    if err := e.persister.Persist(ctx, record); err != nil {
        return Evidence{}, fmt.Errorf("per: persist transition: %w", err)
    }
    e.pending = &pendingTransition{
        record:record, actorID:request.ActorID, capability:request.Capability,
        expectedVersion:request.ExpectedVersion,
    }
    if err := e.replicator.Replicate(ctx, record); err != nil {
        return Evidence{}, fmt.Errorf("per: replicate transition: %w", err)
    }
    e.commit(record)
    return evidence, nil
}

func (e *Entity) commit(record Record) {
    authority, err := authorityFromSnapshot(record.Authority)
    if err != nil {
        panic("per: internally generated record contains invalid authority snapshot")
    }
    e.identity = record.Identity
    // The source process relinquishes the entity after the transfer is committed.
    // The destination must recover from the verified journal to become an active custodian.
    if record.Evidence.Custody != nil { e.custodyRelinquished = true }
    e.state = record.Snapshot.Data()
    e.contentManifestCID = record.Evidence.ContentManifestCID
    e.authority = authority
    e.version = record.Snapshot.Version
    e.previousEvidence = record.Evidence.Hash
    e.history = append(e.history, record.Evidence)
    e.transitionIDs[record.Evidence.TransitionID] = struct{}{}
    e.pending = nil
}
