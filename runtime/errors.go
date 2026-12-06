// ES: Los errores sentinela forman el vocabulario estable de rechazo del runtime y
// permiten que servicios reaccionen con errors.Is sin inspeccionar textos internos.
// EN: Sentinel errors form the runtime's stable rejection vocabulary and let services
// use errors.Is without inspecting internal message text.
package per

import "errors"

var (
	ErrInvalidConfig = errors.New("per: incomplete entity configuration")
	ErrUnauthorized = errors.New("per: actor lacks authority or capability")
	ErrStaleVersion = errors.New("per: expected version does not match current version")
	ErrInvalidProposal = errors.New("per: transition proposal is incomplete")
	ErrVersionExhausted = errors.New("per: entity version exhausted")
	ErrAtomicOutboxRequired = errors.New("per: persister must atomically persist record and outbox message")
	ErrInvalidOutboxClaim = errors.New("per: invalid outbox worker, limit, or lease")
	ErrOutboxLeaseLost = errors.New("per: outbox lease lost or expired")
	ErrRecoveryUnavailable = errors.New("per: configured persister does not support entity recovery")
	ErrCorruptRecord = errors.New("per: durable entity record is corrupt or causally inconsistent")
)
