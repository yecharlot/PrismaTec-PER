// ES: Los errores sentinela forman el vocabulario estable de rechazo del runtime y
// permiten que servicios reaccionen con errors.Is sin inspeccionar textos internos.
// EN: Sentinel errors form the runtime's stable rejection vocabulary and let services
// use errors.Is without inspecting internal message text.
package per

import "errors"

var (
	// ErrInvalidConfig means required identity or adapter boundaries are missing.
	// ES: La entidad no se construye con dependencias críticas ausentes.
	// EN: The entity cannot be constructed with critical dependencies missing.
	ErrInvalidConfig = errors.New("per: incomplete entity configuration")

	// ErrUnauthorized means the authenticated actor lacks the requested capability.
	// ES: Identidad autenticada no equivale a autoridad concedida.
	// EN: An authenticated identity is not the same as granted authority.
	ErrUnauthorized = errors.New("per: actor lacks authority or capability")

	// ErrStaleVersion means the proposal was based on a superseded entity version.
	// ES: El actor debe volver a leer memoria y decidir una nueva propuesta.
	// EN: The actor must reread memory and decide on a new proposal.
	ErrStaleVersion = errors.New("per: expected version does not match current version")

	// ErrInvalidProposal means required transition fields or its operation are missing.
	// ES: Una propuesta incompleta no alcanza las barreras de autenticación ni ejecución.
	// EN: An incomplete proposal does not reach authentication or execution gates.
	ErrInvalidProposal = errors.New("per: transition proposal is incomplete")

	// ErrVersionExhausted means the entity cannot advance without wrapping its version.
	// ES: La versión nunca vuelve a cero por desbordamiento.
	// EN: The version never wraps back to zero.
	ErrVersionExhausted = errors.New("per: entity version exhausted")

	ErrAtomicOutboxRequired = errors.New("per: persister must atomically persist record and outbox message")
	ErrInvalidOutboxClaim = errors.New("per: invalid outbox worker, limit, or lease")
	ErrOutboxLeaseLost = errors.New("per: outbox lease lost or expired")
)
