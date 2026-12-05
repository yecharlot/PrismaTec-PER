// ES: La autoridad establece quién puede proponer qué cambios. La autenticación
// identifica al actor, pero no le concede por sí misma permiso sobre una entidad.
// EN: Authority defines who may propose which changes. Authentication identifies an
// actor but does not itself grant permission over an entity.
package per

import "context"

// Authority grants capabilities to named actors under the entity's authority.
// ES: La autoridad pertenece al modelo de la entidad; poseer un ID de actor no basta.
// EN: Authority belongs to the entity's model; possessing an actor ID is insufficient.
type Authority struct {
	OwnerID string
	grants  map[string]map[string]bool
}

// NewAuthority constructs an authority map and defensively copies all grants.
// ES: El propietario y las concesiones se mantienen diferenciados y no comparten mapas.
// EN: The owner and grants remain distinct and do not share caller-owned maps.
func NewAuthority(owner string, grants map[string][]string) Authority {
	copied := make(map[string]map[string]bool, len(grants))
	for actor, capabilities := range grants {
		copied[actor] = make(map[string]bool, len(capabilities))
		for _, capability := range capabilities {
			copied[actor][capability] = true
		}
	}
	return Authority{OwnerID: owner, grants: copied}
}

// allows reports whether an actor is owner or explicitly granted the capability.
func (a Authority) allows(actor, capability string) bool {
	if actor == a.OwnerID && a.OwnerID != "" {
		return true
	}
	return a.grants[actor][capability]
}

// Authenticator establishes that a proposal's actor is genuine.
// ES: La autenticación responde quién presenta la propuesta; no concede autoridad.
// EN: Authentication answers who submitted the proposal; it does not grant authority.
type Authenticator interface {
	Authenticate(context.Context, string) error
}
