package arkea

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const computationalModelObjectPrefix = "computational-model:"

type computationalModelGraphPayload struct {
	SourceRootCID       per.RootCID            `json:"source_root_cid"`
	SourceEntityVersion uint64                 `json:"source_entity_version"`
	Model               per.ComputationalModel `json:"model"`
}

// ImportComputationalModels projects the validated models in the committed PER
// snapshot into ARKEA's append-only intellectual graph. PER remains the source
// of truth; graph versions are projection versions, not model or entity versions.
func (m *PERIntellectualGraph) ImportComputationalModels(
	ctx context.Context,
	expectedVersion uint64,
	now time.Time,
) (GraphImportResult, error) {
	if m == nil || m.entity == nil || m.store == nil || ctx == nil || now.IsZero() {
		return GraphImportResult{}, fmt.Errorf("arkea: invalid computational-model graph import")
	}
	snapshot := m.entity.Snapshot()
	if snapshot.Version != expectedVersion {
		return GraphImportResult{}, per.ErrStaleVersion
	}
	models, err := per.ListComputationalModels(snapshot)
	if err != nil {
		return GraphImportResult{}, err
	}
	if len(models) == 0 {
		return GraphImportResult{}, nil
	}
	graph, err := m.Load(ctx)
	if err != nil {
		return GraphImportResult{}, err
	}
	latest := make(map[string]GraphObject)
	for _, object := range graph.Objects {
		if object.Kind != GraphObjectComputationalModel {
			continue
		}
		if previous, ok := latest[object.ID]; !ok || previous.Version < object.Version {
			latest[object.ID] = object
		}
	}

	delta := GraphDelta{}
	for _, model := range models {
		if err := ctx.Err(); err != nil {
			return GraphImportResult{}, err
		}
		objectID := computationalModelObjectPrefix + model.ID
		version := uint64(1)
		if previous, exists := latest[objectID]; exists {
			var prior computationalModelGraphPayload
			if err := json.Unmarshal(previous.Payload, &prior); err != nil {
				return GraphImportResult{}, fmt.Errorf("arkea: decode prior computational-model projection %q: %w", objectID, err)
			}
			if err := prior.Model.Validate(); err != nil {
				return GraphImportResult{}, fmt.Errorf("arkea: prior computational-model projection %q is invalid: %w", objectID, err)
			}
			if prior.SourceRootCID != m.entity.Identity().RootCID || prior.Model.ID != model.ID {
				return GraphImportResult{}, fmt.Errorf("arkea: computational-model projection owner or identity mismatch for %q", objectID)
			}
			if prior.Model.ContentDigest == model.ContentDigest {
				continue
			}
			if previous.Version == ^uint64(0) {
				return GraphImportResult{}, fmt.Errorf("arkea: computational-model graph version exhausted for %q", objectID)
			}
			version = previous.Version + 1
		}
		payload, err := json.Marshal(computationalModelGraphPayload{
			SourceRootCID:       m.entity.Identity().RootCID,
			SourceEntityVersion: snapshot.Version,
			Model:               model,
		})
		if err != nil {
			return GraphImportResult{}, err
		}
		object, err := NewGraphObject(
			graph.RootCID,
			objectID,
			GraphObjectComputationalModel,
			version,
			payload,
			nil,
			model.EvidenceCIDs,
		)
		if err != nil {
			return GraphImportResult{}, fmt.Errorf("arkea: construct computational-model graph object %q: %w", objectID, err)
		}
		delta.Objects = append(delta.Objects, object)
		latest[objectID] = object
	}
	if len(delta.Objects) == 0 {
		return GraphImportResult{}, nil
	}
	event, err := m.Commit(ctx, delta, expectedVersion, now)
	if err != nil {
		return GraphImportResult{}, err
	}
	return GraphImportResult{Event: &event, ImportedObjects: len(delta.Objects)}, nil
}
