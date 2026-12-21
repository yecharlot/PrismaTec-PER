// ES: La evidencia causal describe el vínculo entre una transición y el estado que
// produjo. Se concentra aquí la representación estable que intercambian los adaptadores.
// EN: Causal evidence describes the link between a transition and the state it produced.
// This file contains the stable representation exchanged with adapters.
package per

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// Evidence is causal proof material linking one committed version to its predecessor.
// ES: El hash encadena identidad, propuesta, versiones, memoria y evidencia previa.
// EN: The hash links identity, proposal, versions, memory, and preceding evidence.
type Evidence struct {
	TransitionID        string  `json:"transition_id"`
	RootCID             RootCID `json:"root_cid"`
	ActorID             string  `json:"actor_id"`
	FromVersion         uint64  `json:"from_version"`
	ToVersion           uint64  `json:"to_version"`
	PreviousHash        string  `json:"previous_hash,omitempty"`
	StateHash           string  `json:"state_hash"`
	AuthorizationDigest string  `json:"authorization_digest,omitempty"`
	Hash                string  `json:"hash"`
}

// Record is the durable/replicable unit produced by an accepted transition.
// ES: Agrupa identidad, snapshot y evidencia para preservar su relación causal.
// EN: It groups identity, snapshot, and evidence to preserve their causal relationship.
type Record struct {
	Identity         Identity                 `json:"identity"`
	Snapshot         Snapshot                 `json:"snapshot"`
	Evidence         Evidence                 `json:"evidence"`
	Authorization    *TransitionAuthorization `json:"authorization,omitempty"`
	Cognition        *CognitiveRecord         `json:"cognition,omitempty"`
	AOSDefinitionCID string                   `json:"aos_definition_cid,omitempty"`
	AOSDefinition    *AOSDefinitionBlock      `json:"aos_definition,omitempty"`
}

// makeEvidence calculates deterministic state and causal hashes for a candidate version.
// ES: JSON codifica mapas de claves string de forma determinista en Go; el hash final
// cubre todos los campos salvo su propio valor.
// EN: Go deterministically encodes string-keyed maps as JSON; the final hash covers all
// fields except its own value.
func makeEvidence(root RootCID, request TransitionRequest, from uint64, next Snapshot, previous string) (Evidence, error) {
	return makeEvidenceWithAuthorization(root, request, from, next, previous, "")
}

func makeEvidenceWithAuthorization(root RootCID, request TransitionRequest, from uint64, next Snapshot, previous, authorizationDigest string) (Evidence, error) {
	stateBytes, err := json.Marshal(next.values)
	if err != nil {
		return Evidence{}, err
	}
	stateDigest := sha256.Sum256(stateBytes)
	evidence := Evidence{
		TransitionID:        request.ID,
		RootCID:             root,
		ActorID:             request.ActorID,
		FromVersion:         from,
		ToVersion:           next.Version,
		PreviousHash:        previous,
		StateHash:           hex.EncodeToString(stateDigest[:]),
		AuthorizationDigest: authorizationDigest,
	}
	canonical, err := json.Marshal(evidence)
	if err != nil {
		return Evidence{}, err
	}
	digest := sha256.Sum256(canonical)
	evidence.Hash = hex.EncodeToString(digest[:])
	return evidence, nil
}
