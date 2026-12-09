package per

import (
	"encoding/json"
	"fmt"
	"sort"
)

// AOSAssemblyOrganism is an identity-preserving reference to a declared
// organism. The assembler never merges organisms or changes their OIDs.
type AOSAssemblyOrganism struct {
	OID     string `json:"oid"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Kind    string `json:"kind"`
}

// AOSAssemblyPlan is a deterministic, immutable-by-convention composition
// description. It is metadata only: it neither grants authority nor executes,
// deploys, or mutates any organism.
type AOSAssemblyPlan struct {
	RootCID       RootCID               `json:"root_cid"`
	DefinitionCID string                `json:"definition_cid"`
	AssemblyCID   string                `json:"assembly_cid"`
	Organisms     []AOSAssemblyOrganism `json:"organisms"`
	Bindings      []AOSResolvedBinding  `json:"bindings"`
	Order         []string              `json:"order"`
}

type aosAssemblyPayload struct {
	RootCID       RootCID               `json:"root_cid"`
	DefinitionCID string                `json:"definition_cid"`
	Organisms     []AOSAssemblyOrganism `json:"organisms"`
	Bindings      []AOSResolvedBinding  `json:"bindings"`
	Order         []string              `json:"order"`
}

// AssembleAOSManifest builds a deterministic provider-before-consumer plan
// from explicit assembly membership and explicit contract binds. If Assemble
// is empty, every declared organism is included. Cycles and partial bindings
// across the selected composition boundary fail closed.
func AssembleAOSManifest(manifest AOSManifest) (AOSAssemblyPlan, error) {
	if err := manifest.Validate(); err != nil {
		return AOSAssemblyPlan{}, fmt.Errorf("per: validate AOS assembly: %w", err)
	}
	definitionCID, err := manifest.DefinitionCID()
	if err != nil {
		return AOSAssemblyPlan{}, err
	}
	resolved, err := ResolveAOSContracts(manifest)
	if err != nil {
		return AOSAssemblyPlan{}, err
	}

	declared := make(map[string]AOSOrganismDecl, len(manifest.Organisms))
	for _, organism := range manifest.Organisms {
		declared[organism.OID] = organism
	}
	selected := make(map[string]struct{}, len(manifest.Organisms))
	if len(manifest.Assemble) == 0 {
		for oid := range declared {
			selected[oid] = struct{}{}
		}
	} else {
		for _, oid := range manifest.Assemble {
			if _, duplicate := selected[oid]; duplicate {
				return AOSAssemblyPlan{}, fmt.Errorf("%w: duplicate AOS assembly member %s", ErrInvalidConfig, oid)
			}
			selected[oid] = struct{}{}
		}
	}

	organisms := make([]AOSAssemblyOrganism, 0, len(selected))
	for oid := range selected {
		declaration, exists := declared[oid]
		if !exists {
			return AOSAssemblyPlan{}, fmt.Errorf("%w: unknown AOS assembly member %s", ErrInvalidConfig, oid)
		}
		organisms = append(organisms, AOSAssemblyOrganism{
			OID: declaration.OID, Name: declaration.Name,
			Version: declaration.Version, Kind: declaration.Kind,
		})
	}
	sort.Slice(organisms, func(i, j int) bool { return organisms[i].OID < organisms[j].OID })

	bindings := make([]AOSResolvedBinding, 0, len(resolved))
	indegree := make(map[string]int, len(selected))
	dependents := make(map[string][]string, len(selected))
	for oid := range selected {
		indegree[oid] = 0
	}
	for _, binding := range resolved {
		_, consumerSelected := selected[binding.ConsumerOID]
		_, providerSelected := selected[binding.ProviderOID]
		if consumerSelected != providerSelected {
			return AOSAssemblyPlan{}, fmt.Errorf("%w: AOS assembly omits one endpoint of binding %s@%s",
				ErrInvalidConfig, binding.Contract, binding.Version)
		}
		if !consumerSelected {
			continue
		}
		bindings = append(bindings, binding)
		// A consumer depends on its provider, so the provider precedes it.
		indegree[binding.ConsumerOID]++
		dependents[binding.ProviderOID] = append(dependents[binding.ProviderOID], binding.ConsumerOID)
	}
	sort.Slice(bindings, func(i, j int) bool {
		a, b := bindings[i], bindings[j]
		if a.ConsumerOID != b.ConsumerOID { return a.ConsumerOID < b.ConsumerOID }
		if a.ProviderOID != b.ProviderOID { return a.ProviderOID < b.ProviderOID }
		if a.Contract != b.Contract { return a.Contract < b.Contract }
		return a.Version < b.Version
	})
	for provider := range dependents {
		sort.Strings(dependents[provider])
	}

	ready := make([]string, 0, len(selected))
	for oid, degree := range indegree {
		if degree == 0 { ready = append(ready, oid) }
	}
	sort.Strings(ready)
	order := make([]string, 0, len(selected))
	for len(ready) > 0 {
		oid := ready[0]
		ready = ready[1:]
		order = append(order, oid)
		for _, consumer := range dependents[oid] {
			indegree[consumer]--
			if indegree[consumer] == 0 {
				ready = append(ready, consumer)
				sort.Strings(ready)
			}
		}
	}
	if len(order) != len(selected) {
		return AOSAssemblyPlan{}, fmt.Errorf("%w: cyclic AOS assembly dependencies", ErrInvalidConfig)
	}

	payload := aosAssemblyPayload{
		RootCID: manifest.RootCID, DefinitionCID: definitionCID,
		Organisms: organisms, Bindings: bindings, Order: order,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return AOSAssemblyPlan{}, fmt.Errorf("per: encode AOS assembly plan: %w", err)
	}
	assemblyCID, err := ContentCID(encoded)
	if err != nil {
		return AOSAssemblyPlan{}, err
	}
	return AOSAssemblyPlan{
		RootCID: payload.RootCID, DefinitionCID: payload.DefinitionCID,
		AssemblyCID: assemblyCID, Organisms: organisms,
		Bindings: bindings, Order: order,
	}, nil
}
