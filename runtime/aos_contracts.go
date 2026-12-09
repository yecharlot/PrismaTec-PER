package per

import "fmt"

// AOSResolvedBinding is a validated, explicit edge between two organism
// declarations. It describes interface compatibility; it grants no authority.
type AOSResolvedBinding struct {
	ConsumerOID string
	ProviderOID string
	Contract    string
	Version     string
}

// ResolveAOSContracts resolves every requires declaration through exactly one
// explicit bind. It deliberately performs no implicit provider discovery,
// version coercion, cross-manifest lookup, or authorization grant.
func ResolveAOSContracts(manifest AOSManifest) ([]AOSResolvedBinding, error) {
	if err := manifest.Validate(); err != nil {
		return nil, fmt.Errorf("per: validate AOS contracts: %w", err)
	}

	organisms := make(map[string]AOSOrganismDecl, len(manifest.Organisms))
	for _, organism := range manifest.Organisms {
		organisms[organism.OID] = organism
	}

	type requirement struct {
		consumer string
		name     string
		version  string
	}
	requirements := make(map[requirement]struct{})
	for _, organism := range manifest.Organisms {
		for _, contract := range organism.Contracts {
			if contract.Role != "requires" {
				continue
			}
			key := requirement{consumer: organism.OID, name: contract.Name, version: contract.Version}
			if _, exists := requirements[key]; exists {
				return nil, fmt.Errorf("%w: duplicate AOS requirement %s on %s", ErrInvalidConfig, contract.Name, organism.OID)
			}
			requirements[key] = struct{}{}
		}
	}

	resolved := make([]AOSResolvedBinding, 0, len(manifest.Binds))
	seen := make(map[requirement]struct{}, len(manifest.Binds))
	for _, bind := range manifest.Binds {
		key := requirement{consumer: bind.Consumer, name: bind.Contract, version: bind.Version}
		if _, required := requirements[key]; !required {
			return nil, fmt.Errorf("%w: AOS bind does not satisfy a declared requirement: %s", ErrInvalidConfig, bind.Contract)
		}
		if _, duplicate := seen[key]; duplicate {
			return nil, fmt.Errorf("%w: ambiguous AOS binding for %s on %s", ErrInvalidConfig, bind.Contract, bind.Consumer)
		}
		consumer, consumerOK := organisms[bind.Consumer]
		provider, providerOK := organisms[bind.Provider]
		if !consumerOK || !providerOK || consumer.OID == provider.OID {
			return nil, fmt.Errorf("%w: invalid AOS binding endpoints", ErrInvalidConfig)
		}
		if !hasAOSContract(consumer.Contracts, bind.Contract, bind.Version, "requires") ||
			!hasAOSContract(provider.Contracts, bind.Contract, bind.Version, "provides") {
			return nil, fmt.Errorf("%w: incompatible AOS contract %s@%s", ErrInvalidConfig, bind.Contract, bind.Version)
		}
		seen[key] = struct{}{}
		resolved = append(resolved, AOSResolvedBinding{
			ConsumerOID: bind.Consumer,
			ProviderOID: bind.Provider,
			Contract:    bind.Contract,
			Version:     bind.Version,
		})
	}

	for required := range requirements {
		if _, exists := seen[required]; !exists {
			return nil, fmt.Errorf("%w: unresolved AOS requirement %s@%s for %s; an explicit bind is required",
				ErrInvalidConfig, required.name, required.version, required.consumer)
		}
	}
	return resolved, nil
}
