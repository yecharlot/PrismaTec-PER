// ES: Los errores sentinela forman el vocabulario estable de rechazo del runtime.
// EN: Sentinel errors form the runtime's stable rejection vocabulary.
package per

import "errors"

var (
	ErrInvalidConfig              = errors.New("per: incomplete entity configuration")
	ErrUnauthorized               = errors.New("per: actor lacks authority or capability")
	ErrStaleVersion               = errors.New("per: expected version does not match current version")
	ErrInvalidProposal            = errors.New("per: transition proposal is incomplete")
	ErrVersionExhausted           = errors.New("per: entity version exhausted")
	ErrAtomicOutboxRequired       = errors.New("per: persister must atomically persist record and outbox content")
	ErrInvalidOutboxClaim         = errors.New("per: invalid outbox worker, limit, or lease")
	ErrOutboxLeaseLost            = errors.New("per: outbox lease lost or expired")
	ErrOutboxMessageExists        = errors.New("per: outbox message ID already exists")
	ErrRecoveryUnavailable        = errors.New("per: configured persister does not support entity recovery")
	ErrCorruptRecord              = errors.New("per: content-addressed entity record is corrupt or causally inconsistent")
	ErrStrictAuthorityRequired    = errors.New("per: RootCID authority history requires strict signed-transition recovery")
	ErrCustodyUnauthorized        = errors.New("per: peer is not authorized to custody this entity")
	ErrInvalidCapability          = errors.New("per: invalid content capability")
	ErrPrivateContentAccessDenied = errors.New("per: private content access denied")
	ErrPrivateBlockRequired       = errors.New("per: private block requires capability exchange")
	ErrCommunicationQueueFull     = errors.New("per: Bitswap outbound queue is full")
)
