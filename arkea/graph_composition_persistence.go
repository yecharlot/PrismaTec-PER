package arkea

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

type graphCompositionValidationPayload struct {
	ProposalObjectID string                     `json:"proposal_object_id"`
	ParentRootCID    string                     `json:"parent_root_cid"`
	ParentVersion    uint64                     `json:"parent_version"`
	Contract         GraphCompositionContract   `json:"contract"`
	Assessment       GraphCompositionAssessment `json:"assessment"`
}

type GraphCompositionPersistenceResult struct {
	Event          *IntellectualGraphEvent    `json:"event,omitempty"`
	ValidationID   string                     `json:"validation_id"`
	Assessment     GraphCompositionAssessment `json:"assessment"`
	AlreadyPresent bool                       `json:"already_present"`
}

// PersistGraphCompositionAssessment recomputes the structural assessment,
// binds it to the exact persisted proposal, and appends the contract and result
// through PER. It persists no claim of semantic correctness.
func PersistGraphCompositionAssessment(ctx context.Context, graphStore *PERIntellectualGraph, proposal GraphDecompositionProposal, contract GraphCompositionContract, expectedGraphVersion uint64, now time.Time) (GraphCompositionPersistenceResult, error) {
	if ctx == nil || graphStore == nil || now.IsZero() {
		return GraphCompositionPersistenceResult{}, fmt.Errorf("arkea: invalid graph composition persistence request")
	}
	contract = canonicalGraphCompositionContract(contract)
	assessment, err := ValidateGraphCompositionForProposal(proposal, contract)
	if err != nil {
		return GraphCompositionPersistenceResult{}, err
	}
	graph, err := graphStore.Load(ctx)
	if err != nil {
		return GraphCompositionPersistenceResult{}, err
	}
	proposalID, err := recursiveProposalObjectID(proposal)
	if err != nil {
		return GraphCompositionPersistenceResult{}, err
	}
	proposalRef := GraphObjectRef{RootCID:          graph.RootCID, ObjectID: proposalID, Version: 1}
	var persistedProposal *GraphObject
	for i := range graph.Objects {
		object := &graph.Objects[i]
		if object.ID == proposalID && object.Version == 1 && object.Kind == GraphObjectCandidate {
			persistedProposal = object
			break
		}
	}
	if persistedProposal == nil {
		return GraphCompositionPersistenceResult{}, fmt.Errorf("arkea: recursive proposal %q must be persisted before its composition assessment", proposalID)
	}
	expectedPayload, err := json.Marshal(proposal)
	if err != nil {
		return GraphCompositionPersistenceResult{}, err
	}
	if string(persistedProposal.Payload) != string(expectedPayload) {
		return GraphCompositionPersistenceResult{}, fmt.Errorf("arkea: persisted proposal payload differs from composition assessment target")
	}
	payload := graphCompositionValidationPayload{
		ProposalObjectID: proposalID,
		ParentRootCID:    string(proposal.ParentRootCID),
		ParentVersion:    proposal.ParentVersion,
		Contract:         contract,
		Assessment:       assessment,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return GraphCompositionPersistenceResult{}, err
	}
	sum := sha256.Sum256(encoded)
	validationID := "recursive-composition-validation:" + hex.EncodeToString(sum[:])
	evidence := append([]string(nil), proposal.Need.EvidenceCIDs...)
	for _, component := range proposal.Components {
		evidence = append(evidence, component.EvidenceCIDs...)
	}
	evidence = uniqueSorted(evidence)
	validationObject, err := NewGraphObject(
		graph.RootCID, validationID, GraphObjectValidation, 1, encoded,
		[]GraphObjectRef{proposalRef}, evidence,
	)
	if err != nil {
		return GraphCompositionPersistenceResult{}, err
	}
	relation := GraphRelation{
		RootCID:          graph.RootCID,
		ID:               validationID + ":assesses",
		Kind:             GraphAssessedBy,
		Version:          1,
		Source:           proposalRef,
		Target:           GraphObjectRef{RootCID: graph.RootCID, ObjectID: validationID, Version: 1},
		NonPropositional: true,
		EvidenceCIDs:     evidence,
	}
	result := GraphCompositionPersistenceResult{
		ValidationID: validationID,
		Assessment:   assessment,
	}
	var delta GraphDelta
	existingObject := false
	for _, object := range graph.Objects {
		if object.ID == validationID && object.Version == 1 {
			if object.ContentDigest != validationObject.ContentDigest {
				return GraphCompositionPersistenceResult{}, fmt.Errorf("arkea: composition validation identity collision")
			}
			existingObject = true
		}
	}
	existingRelation := false
	for _, current := range graph.Relations {
		if current.ID == relation.ID && current.Version == 1 {
			if current.Source != relation.Source || current.Target != relation.Target || current.Kind != relation.Kind {
				return GraphCompositionPersistenceResult{}, fmt.Errorf("arkea: composition assessment relation collision")
			}
			existingRelation = true
		}
	}
	if existingObject && existingRelation {
		result.AlreadyPresent = true
		return result, nil
	}
	if !existingObject {
		delta.Objects = append(delta.Objects, validationObject)
	}
	if !existingRelation {
		delta.Relations = append(delta.Relations, relation)
	}
	event, err := graphStore.Commit(ctx, delta, expectedGraphVersion, now.UTC())
	if err != nil {
		return GraphCompositionPersistenceResult{}, err
	}
	result.Event = &event
	return result, nil
}
