package arkea

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

type GraphRecursivePersistenceResult struct {
	Event              *IntellectualGraphEvent `json:"event,omitempty"`
	PersistedProposals int                     `json:"persisted_proposals"`
	AlreadyPresent     bool                    `json:"already_present"`
}

// PersistGraphRecursiveDecomposition appends proposal objects and typed
// composed-from relations to the intellectual graph. PER remains the only
// authority that commits the new graph head. Repeating the same plan is
// idempotent when its proposal objects and relations are already present.
func PersistGraphRecursiveDecomposition(ctx context.Context, graphStore *PERIntellectualGraph, plan GraphRecursiveDecompositionPlan, expectedGraphVersion uint64, now time.Time) (GraphRecursivePersistenceResult, error) {
	if ctx == nil || graphStore == nil || plan.Root == nil || now.IsZero() {
		return GraphRecursivePersistenceResult{}, fmt.Errorf("arkea: invalid recursive graph persistence request")
	}
	graph, err := graphStore.Load(ctx)
	if err != nil {
		return GraphRecursivePersistenceResult{}, err
	}
	existingObjects := make(map[string]GraphObject, len(graph.Objects))
	for _, object := range graph.Objects {
		existingObjects[graphObjectKey(object.ID, object.Version)] = object
	}
	existingRelations := make(map[string]GraphRelation, len(graph.Relations))
	for _, relation := range graph.Relations {
		existingRelations[graphObjectKey(relation.ID, relation.Version)] = relation
	}
	delta := GraphDelta{}
	seenProposals := make(map[string]struct{})
	result := GraphRecursivePersistenceResult{}

	var collect func(*GraphRecursiveDecompositionNode) error
	collect = func(node *GraphRecursiveDecompositionNode) error {
		if node == nil {
			return nil
		}
		if node.Proposal != nil {
			proposal := *node.Proposal
			if proposal.ParentRootCID != plan.ParentRootCID || proposal.ParentVersion != plan.ParentVersion {
				return fmt.Errorf("arkea: proposal %q is bound to a different PER snapshot", proposal.NeedID)
			}
			payload, err := json.Marshal(proposal)
			if err != nil {
				return err
			}
			proposalID, err := recursiveProposalObjectID(proposal)
			if err != nil {
				return err
			}
			if _, duplicate := seenProposals[proposalID]; !duplicate {
				seenProposals[proposalID] = struct{}{}
				provenance := make([]GraphObjectRef, 0, len(proposal.Components))
				evidence := append([]string(nil), proposal.Need.EvidenceCIDs...)
				for _, component := range proposal.Components {
					if component.AbstractionRef.RootCID != graph.RootCID || component.AbstractionRef.External {
						return fmt.Errorf("arkea: proposal %q references an abstraction outside the local graph", proposal.NeedID)
					}
					sourceObject, exists := existingObjects[graphObjectKey(component.AbstractionRef.ObjectID, component.AbstractionRef.Version)]
					if !exists || sourceObject.Kind != GraphObjectAbstraction {
						return fmt.Errorf("arkea: proposal %q references a missing or non-abstraction graph object", proposal.NeedID)
					}
					var persistedAbstraction Abstraction
					if err := json.Unmarshal(sourceObject.Payload, &persistedAbstraction); err != nil {
						return fmt.Errorf("arkea: decode referenced source abstraction: %w", err)
					}
					if err := persistedAbstraction.Validate(); err != nil {
						return fmt.Errorf("arkea: referenced source abstraction is invalid: %w", err)
					}
					persistedDescriptor, err := json.Marshal(persistedAbstraction)
					if err != nil {
						return err
					}
					proposedDescriptor, err := json.Marshal(component.SourceAbstraction)
					if err != nil {
						return err
					}
					if string(persistedDescriptor) != string(proposedDescriptor) {
						return fmt.Errorf("arkea: proposal %q source descriptor differs from referenced graph version", proposal.NeedID)
					}
					capabilityFound := false
					for _, declared := range persistedAbstraction.Capabilities {
						if declared == component.Capability {
							capabilityFound = true
							break
						}
					}
					if !capabilityFound {
						return fmt.Errorf("arkea: proposal %q capability is absent from its referenced graph abstraction", proposal.NeedID)
					}
					provenance = append(provenance, component.AbstractionRef)
					evidence = append(evidence, component.EvidenceCIDs...)
				}
				evidence = uniqueSorted(evidence)
				candidateObject, err := NewGraphObject(graph.RootCID, proposalID, GraphObjectCandidate, 1, payload, provenance, evidence)
				if err != nil {
					return err
				}
				if previous, exists := existingObjects[graphObjectKey(proposalID, 1)]; exists {
					if previous.ContentDigest != candidateObject.ContentDigest {
						return fmt.Errorf("arkea: persisted recursive proposal fingerprint collision")
					}
				} else {
					delta.Objects = append(delta.Objects, candidateObject)
					existingObjects[graphObjectKey(proposalID, 1)] = candidateObject
					result.PersistedProposals++
				}
				for _, component := range proposal.Components {
					relationID := proposalID + ":composed-from:" + component.AbstractionRef.ObjectID + ":" + fmt.Sprint(component.AbstractionRef.Version)
					relation := GraphRelation{
						RootCID: graph.RootCID, ID: relationID, Kind: GraphComposedFrom, Version: 1,
						Source: GraphObjectRef{RootCID: graph.RootCID, ObjectID: proposalID, Version: 1},
						Target: component.AbstractionRef, NonPropositional: true,
						EvidenceCIDs: append([]string(nil), component.EvidenceCIDs...),
					}
					key := graphObjectKey(relation.ID, relation.Version)
					if previous, exists := existingRelations[key]; exists {
						if previous.Source != relation.Source || previous.Target != relation.Target || previous.Kind != relation.Kind {
							return fmt.Errorf("arkea: persisted recursive proposal relation collision")
						}
						continue
					}
					delta.Relations = append(delta.Relations, relation)
					existingRelations[key] = relation
				}
			}
		}
		for _, child := range node.Children {
			if node.Proposal != nil && child != nil && child.Proposal != nil {
				parentID, err := recursiveProposalObjectID(*node.Proposal)
				if err != nil {
					return err
				}
				childID, err := recursiveProposalObjectID(*child.Proposal)
				if err != nil {
					return err
				}
				relationID := parentID + ":decomposes-into:" + childID
				relation := GraphRelation{
					RootCID: graph.RootCID, ID: relationID, Kind: GraphDecomposesInto, Version: 1,
					Source:           GraphObjectRef{RootCID: graph.RootCID, ObjectID: parentID, Version: 1},
					Target:           GraphObjectRef{RootCID: graph.RootCID, ObjectID: childID, Version: 1},
					NonPropositional: true,
					EvidenceCIDs:     append([]string(nil), child.Need.EvidenceCIDs...),
				}
				key := graphObjectKey(relation.ID, relation.Version)
				if previous, exists := existingRelations[key]; exists {
					if previous.Source != relation.Source || previous.Target != relation.Target || previous.Kind != relation.Kind {
						return fmt.Errorf("arkea: persisted recursive hierarchy relation collision")
					}
				} else {
					delta.Relations = append(delta.Relations, relation)
					existingRelations[key] = relation
				}
			}
			if err := collect(child); err != nil {
				return err
			}
		}
		return nil
	}
	if err := collect(plan.Root); err != nil {
		return GraphRecursivePersistenceResult{}, err
	}
	if len(delta.Objects)+len(delta.Relations) == 0 {
		result.AlreadyPresent = true
		return result, nil
	}
	sort.Slice(delta.Objects, func(i, j int) bool { return delta.Objects[i].ID < delta.Objects[j].ID })
	sort.Slice(delta.Relations, func(i, j int) bool { return delta.Relations[i].ID < delta.Relations[j].ID })
	event, err := graphStore.Commit(ctx, delta, expectedGraphVersion, now.UTC())
	if err != nil {
		return GraphRecursivePersistenceResult{}, err
	}
	result.Event = &event
	return result, nil
}


// recursiveProposalObjectID derives the stable graph object identity from the
// complete proposal payload. It does not confer PER identity or authority.
func recursiveProposalObjectID(proposal GraphDecompositionProposal) (string, error) {
	payload, err := json.Marshal(proposal)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(payload)
	return "recursive-proposal:" + hex.EncodeToString(sum[:]), nil
}
