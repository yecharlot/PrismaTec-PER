package per

import "errors"

var (
    ErrInvalidConfig = errors.New("per: incomplete entity configuration")
    ErrUnauthorized = errors.New("per: actor lacks authority or capability")
    ErrStaleVersion = errors.New("per: expected version does not match current version")
    ErrInvalidProposal = errors.New("per: transition proposal is incomplete")
    ErrDuplicateTransition = errors.New("per: transition ID has already been used")
    ErrInvalidJournal = errors.New("per: journal does not represent a valid entity history")
    ErrIdentityMismatch = errors.New("per: recovered identity does not match requested identity")
    ErrAuthorityMismatch = errors.New("per: recovered authority does not match supplied authority")
    ErrJournalConflict = errors.New("per: journal transition ID conflicts with an existing record")
    ErrVersionExhausted = errors.New("per: entity version counter exhausted")
    ErrPendingTransition = errors.New("per: a previous transition is awaiting replication; retry it before proposing another")
    ErrInvalidAuthorityMutation = errors.New("per: authority mutation must change exactly one grant without changing the owner")
    ErrInvalidCustodyTransfer = errors.New("per: invalid custody transfer request")
    ErrCustodyProtocolRequired = errors.New("per: custody acceptance protocol is required")
    ErrInvalidCustodyAcceptance = errors.New("per: destination custody acceptance is invalid")
    ErrCustodyReservationConflict = errors.New("per: RootCID already has a different or unavailable custody reservation")
    ErrCustodyIdentityMismatch = errors.New("per: process does not prove possession of the current custodian NodeID key")
    ErrCustodyRelinquished = errors.New("per: this process has relinquished custody and must not mutate the entity")
    ErrStorageLocked = errors.New("per: durable storage is already open by another process")
    ErrStorageLockUnsupported = errors.New("per: inter-process storage locking is unsupported")
    ErrHistoryDivergence = errors.New("per: local and remote entity histories diverge")
    ErrInvalidHistorySignature = errors.New("per: remote history signature is invalid")
    ErrContentStoreRequired = errors.New("per: content block store is required for manifest transitions")
)
