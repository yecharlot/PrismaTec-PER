// ES: La autoridad establece quién puede proponer qué cambios. Autenticación identifica
// al actor, pero no concede permisos. El propietario conserva autoridad de gobernanza,
// no una excepción implícita para ejecutar cualquier capacidad.
// EN: Authority defines who may propose changes. Authentication identifies an actor but
// grants no permissions. The owner retains governance authority, not an implicit bypass.
package per

import (
	"context"
	"encoding/json"
	"sort"
)

type Authority struct {
	OwnerID string
	grants  map[string]map[string]bool
}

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

// allows requires an explicit capability grant. The owner may administer authority
// through a future governed transition, but ownership alone is not a wildcard.
func (a Authority) allows(actor, capability string) bool {
	return a.grants[actor][capability]
}

type authorityJSON struct {
	OwnerID string              `json:"owner_id"`
	Grants  map[string][]string `json:"grants"`
}

func (a Authority) canonical() ([]byte, error) {
	actors := make([]string, 0, len(a.grants))
	for actor := range a.grants { actors = append(actors, actor) }
	sort.Strings(actors)
	grants := make(map[string][]string, len(actors))
	for _, actor := range actors {
		for capability := range a.grants[actor] { grants[actor] = append(grants[actor], capability) }
		sort.Strings(grants[actor])
	}
	return json.Marshal(authorityJSON{OwnerID:a.OwnerID, Grants:grants})
}

func (a Authority) digest() (string, error) {
	data, err := a.canonical()
	if err != nil { return "", err }
	return sha256Hex(data), nil
}

type Authenticator interface {
	Authenticate(context.Context, string) error
}
