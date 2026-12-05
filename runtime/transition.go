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
    Invariants []Invariant
}

func (e *Entity) RequestTransition(ctx context.Context, request TransitionRequest) (Evidence, error) {
    if request.ID == "" || request.ActorID == "" || request.Capability == "" || request.Operation == nil {
        return Evidence{}, ErrInvalidProposal
    }
    e.mu.Lock()
    defer e.mu.Unlock()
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
    nextAuthority := e.authority
    if mutation, ok := request.Operation.(AuthorityMutation); ok {
        // Only the entity's current owner may govern grants or revocations.
        // Ownership authorizes governance, never arbitrary operational capabilities.
        if request.ActorID != e.authority.OwnerID || request.Capability != AuthorityManageCapability {
            return Evidence{}, ErrUnauthorized
        }
        var err error
        nextAuthority, err = mutation.ApplyAuthority(e.authority)
        if err != nil { return Evidence{}, fmt.Errorf("per: authority mutation: %w", err) }
    } else if !e.authority.allows(request.ActorID, request.Capability) {
        return Evidence{}, ErrUnauthorized
    }
    if request.ExpectedVersion != e.version { return Evidence{}, ErrStaleVersion }
    if e.version == ^uint64(0) { return Evidence{}, ErrVersionExhausted }
    draft := &MutableState{values:clone(e.state)}
    if err := request.Operation.Apply(draft); err != nil {
        return Evidence{}, fmt.Errorf("per: execute transition: %w", err)
    }
    next := Snapshot{Version:e.version+1, values:clone(draft.values)}
    for _, invariant := range e.invariants {
        if err := invariant(next); err != nil { return Evidence{}, fmt.Errorf("per: invariant rejected transition: %w", err) }
    }
    authorityHash, err := nextAuthority.digest()
    if err != nil { return Evidence{}, err }
    evidence, err := makeEvidence(e.identity.RootCID, request, e.identity, authorityHash, e.version, next, e.previousEvidence)
    if err != nil { return Evidence{}, fmt.Errorf("per: create causal evidence: %w", err) }
    if !validAuthorityEvolution(e.authority, nextAuthority, evidence) {
        return Evidence{}, ErrInvalidAuthorityMutation
    }
    record := Record{
        Identity:e.identity, Snapshot:next, Authority:nextAuthority.snapshot(),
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
        // Records are validated before persistence; this branch is unreachable for a
        // record created by RequestTransition or accepted by RecoverEntity.
        panic("per: internally generated record contains invalid authority snapshot")
    }
    e.state = record.Snapshot.Data()
    e.authority = authority
    e.version = record.Snapshot.Version
    e.previousEvidence = record.Evidence.Hash
    e.history = append(e.history, record.Evidence)
    e.transitionIDs[record.Evidence.TransitionID] = struct{}{}
    e.pending = nil
}
