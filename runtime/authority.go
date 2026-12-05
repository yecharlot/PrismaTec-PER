// ES: La autoridad establece quién puede proponer qué cambios. La autenticación
// identifica al actor, pero no concede permisos. Las concesiones y revocaciones son
// transiciones gobernadas y quedan selladas en cada registro causal.
// EN: Authority defines who may propose changes. Authentication identifies an actor
// but grants no permissions. Grants and revocations are governed transitions sealed
// into every causal record.
package per

import (
    "context"
    "encoding/json"
    "sort"
)

const AuthorityManageCapability = "authority.manage"

type Authority struct {
    OwnerID string
    grants map[string]map[string]bool
}

func NewAuthority(owner string, grants map[string][]string) Authority {
    copied := make(map[string]map[string]bool, len(grants))
    for actor, capabilities := range grants {
        copied[actor] = make(map[string]bool, len(capabilities))
        for _, capability := range capabilities {
            if actor != "" && capability != "" { copied[actor][capability] = true }
        }
    }
    return Authority{OwnerID: owner, grants: copied}
}

// allows requires an explicit operational grant. Ownership is not an execution wildcard.
func (a Authority) allows(actor, capability string) bool {
    return actor != "" && capability != "" && a.grants[actor][capability]
}

type authorityJSON struct {
    OwnerID string              `json:"owner_id"`
    Grants map[string][]string  `json:"grants"`
}

func (a Authority) snapshot() authorityJSON {
    actors := make([]string, 0, len(a.grants))
    for actor := range a.grants { actors = append(actors, actor) }
    sort.Strings(actors)
    grants := make(map[string][]string, len(actors))
    for _, actor := range actors {
        for capability := range a.grants[actor] { grants[actor] = append(grants[actor], capability) }
        sort.Strings(grants[actor])
    }
    return authorityJSON{OwnerID:a.OwnerID, Grants:grants}
}

func authorityFromSnapshot(snapshot authorityJSON) (Authority, error) {
    if snapshot.OwnerID == "" || snapshot.Grants == nil { return Authority{}, ErrInvalidJournal }
    authority := NewAuthority(snapshot.OwnerID, snapshot.Grants)
    canonical, err := authority.canonical()
    if err != nil { return Authority{}, err }
    original, err := json.Marshal(snapshot)
    if err != nil { return Authority{}, err }
    var normalized authorityJSON
    if err := json.Unmarshal(canonical, &normalized); err != nil { return Authority{}, err }
    normalizedBytes, err := json.Marshal(normalized)
    if err != nil { return Authority{}, err }
    if string(original) != string(normalizedBytes) { return Authority{}, ErrInvalidJournal }
    return authority, nil
}

func (a Authority) canonical() ([]byte, error) { return json.Marshal(a.snapshot()) }

func (a Authority) digest() (string, error) {
    data, err := a.canonical()
    if err != nil { return "", err }
    return sha256Hex(data), nil
}

// AuthorityMutation changes authority only as part of RequestTransition.
type AuthorityMutation interface {
    ApplyAuthority(Authority) (Authority, error)
}

// GrantCapability grants one explicit capability to an actor.
type GrantCapability struct { ActorID, Capability string }

func (g GrantCapability) Apply(*MutableState) error { return nil }
func (g GrantCapability) ApplyAuthority(current Authority) (Authority, error) {
    if g.ActorID == "" || g.Capability == "" { return Authority{}, ErrInvalidProposal }
    next := NewAuthority(current.OwnerID, nil)
    next.grants = cloneGrants(current.grants)
    if next.grants[g.ActorID] == nil { next.grants[g.ActorID] = make(map[string]bool) }
    next.grants[g.ActorID][g.Capability] = true
    return next, nil
}

// RevokeCapability removes one explicit capability from an actor.
type RevokeCapability struct { ActorID, Capability string }

func (r RevokeCapability) Apply(*MutableState) error { return nil }
func (r RevokeCapability) ApplyAuthority(current Authority) (Authority, error) {
    if r.ActorID == "" || r.Capability == "" { return Authority{}, ErrInvalidProposal }
    next := NewAuthority(current.OwnerID, nil)
    next.grants = cloneGrants(current.grants)
    delete(next.grants[r.ActorID], r.Capability)
    if len(next.grants[r.ActorID]) == 0 { delete(next.grants, r.ActorID) }
    return next, nil
}

func cloneGrants(source map[string]map[string]bool) map[string]map[string]bool {
    result := make(map[string]map[string]bool, len(source))
    for actor, capabilities := range source {
        result[actor] = make(map[string]bool, len(capabilities))
        for capability, allowed := range capabilities { if allowed { result[actor][capability] = true } }
    }
    return result
}

type Authenticator interface {
    Authenticate(context.Context, string) error
}
