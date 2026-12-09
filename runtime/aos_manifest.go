package per

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

const AOSManifestSchemaVersion uint8 = 1
const maxAOSManifestBytes = 1 << 20

// AOSManifest is the typed, versioned PER representation of an AlsetOS
// LISPAI-AOS flow. RootCID identifies the persistent organism; DefinitionCID
// identifies this exact declarative version. Updating a manifest never changes
// the organism's RootCID.
type AOSManifest struct {
	SchemaVersion uint8                    `json:"schema_version"`
	RootCID       RootCID                  `json:"root_cid"`
	Platform      string                   `json:"platform"`
	Name          string                   `json:"name"`
	Version       string                   `json:"version"`
	Description   string                   `json:"description,omitempty"`
	Source        string                   `json:"source,omitempty"`
	SurfaceOID    string                   `json:"surface_oid,omitempty"`
	Organisms     []AOSOrganismDecl        `json:"organisms"`
	Surfaces      map[string]AOSUINode     `json:"surfaces,omitempty"`
	Assemble      []string                 `json:"assemble,omitempty"`
	Binds         []AOSContractBind        `json:"binds,omitempty"`
	Tests         []AOSTestCase            `json:"tests,omitempty"`
	Deploy        *AOSDeployTarget         `json:"deploy,omitempty"`
	Meta          map[string]string        `json:"meta,omitempty"`
}

// AOSOrganismDecl preserves the declarative ORGE contract from AlsetOS.
// Capabilities are descriptive declarations only; they never grant PER authority.
type AOSOrganismDecl struct {
	OID          string                     `json:"oid"`
	Name         string                     `json:"name"`
	Version      string                     `json:"version"`
	Kind         string                     `json:"kind"`
	Description  string                     `json:"description,omitempty"`
	Capabilities []string                   `json:"capabilities,omitempty"`
	Goals        []string                   `json:"goals,omitempty"`
	Contracts    []AOSContractRef           `json:"contracts,omitempty"`
	Rules        []AOSRule                  `json:"rules,omitempty"`
	InitialState map[string]json.RawMessage `json:"initial_state,omitempty"`
	Meta         map[string]string          `json:"meta,omitempty"`
}

// AOSContractRef is a versioned provides/requires declaration, not a grant.
type AOSContractRef struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Role    string `json:"role"`
}

// AOSRule is declarative domain logic. Indeterminate remains an explicit branch.
type AOSRule struct {
	ID                  string          `json:"id"`
	When                []AOSCondition  `json:"when"`
	ThenPath            string          `json:"then_path"`
	ThenValue           json.RawMessage `json:"then_value"`
	ThenOnIndeterminate json.RawMessage `json:"then_on_indeterminate,omitempty"`
}

// AOSCondition is one typed state predicate.
type AOSCondition struct {
	Path  string          `json:"path"`
	Op    string          `json:"op"`
	Value json.RawMessage `json:"value,omitempty"`
}

// AOSUINode is a declarative presentation node, not an execution capability.
type AOSUINode struct {
	Type  string            `json:"type"`
	Text  string            `json:"text,omitempty"`
	Bind  string            `json:"bind,omitempty"`
	Emit  string            `json:"emit,omitempty"`
	Src   string            `json:"src,omitempty"`
	Style string            `json:"style,omitempty"`
	Props map[string]string `json:"props,omitempty"`
	Kids  []AOSUINode       `json:"kids,omitempty"`
	Meta  map[string]string `json:"meta,omitempty"`
}

// AOSContractBind connects consumer and provider through a named contract.
type AOSContractBind struct {
	Consumer string `json:"consumer"`
	Provider string `json:"provider"`
	Contract string `json:"contract"`
	Version  string `json:"version"`
}

// AOSTestCase is a declarative post-assembly assertion.
type AOSTestCase struct {
	Name string          `json:"name"`
	Path string          `json:"path"`
	Op   string          `json:"op"`
	Want json.RawMessage `json:"want"`
}

// AOSDeployTarget describes a deployment target without performing deployment.
type AOSDeployTarget struct {
	Name    string   `json:"name"`
	Devices []string `json:"devices,omitempty"`
	OutDir  string   `json:"out_dir,omitempty"`
}

// Validate checks schema, identity linkage, declaration references, and bounds.
// It deliberately does not translate declarations into Authority or Capability.
func (manifest AOSManifest) Validate() error {
	if manifest.SchemaVersion != AOSManifestSchemaVersion || manifest.RootCID == "" ||
		!validAOSText(manifest.Platform, 128) || !validAOSText(manifest.Name, 256) ||
		!validAOSVersion(manifest.Version) || len(manifest.Organisms) == 0 {
		return fmt.Errorf("%w: invalid AOS manifest header", ErrInvalidConfig)
	}
	if len(manifest.Organisms) > 4096 || len(manifest.Surfaces) > 4096 {
		return fmt.Errorf("%w: AOS manifest declaration count exceeded", ErrInvalidConfig)
	}
	organisms := make(map[string]AOSOrganismDecl, len(manifest.Organisms))
	for _, organism := range manifest.Organisms {
		if !validAOSText(organism.OID, 512) || !validAOSText(organism.Name, 256) ||
			!validAOSVersion(organism.Version) || !validAOSText(organism.Kind, 128) {
			return fmt.Errorf("%w: invalid AOS organism declaration", ErrInvalidConfig)
		}
		if _, exists := organisms[organism.OID]; exists {
			return fmt.Errorf("%w: duplicate AOS organism OID %q", ErrInvalidConfig, organism.OID)
		}
		organisms[organism.OID] = organism
		for _, capability := range organism.Capabilities {
			if !validAOSText(capability, 256) {
				return fmt.Errorf("%w: invalid descriptive AOS capability", ErrInvalidConfig)
			}
		}
		for _, goal := range organism.Goals {
			if !validAOSText(goal, 512) {
				return fmt.Errorf("%w: invalid AOS goal", ErrInvalidConfig)
			}
		}
		for _, contract := range organism.Contracts {
			if !validAOSText(contract.Name, 256) || !validAOSVersion(contract.Version) ||
				(contract.Role != "provides" && contract.Role != "requires") {
				return fmt.Errorf("%w: invalid AOS contract declaration", ErrInvalidConfig)
			}
		}
		for _, rule := range organism.Rules {
			if !validAOSText(rule.ID, 256) || !validAOSText(rule.ThenPath, 512) ||
				len(rule.When) == 0 || !validJSONValue(rule.ThenValue) ||
				(len(rule.ThenOnIndeterminate) > 0 && !validJSONValue(rule.ThenOnIndeterminate)) {
				return fmt.Errorf("%w: invalid AOS rule", ErrInvalidConfig)
			}
			for _, condition := range rule.When {
				valueRequired := condition.Op != "exists" && condition.Op != "missing"
				if !validAOSText(condition.Path, 512) || !validAOSOperator(condition.Op) ||
					(valueRequired && !validJSONValue(condition.Value)) ||
					(!valueRequired && len(condition.Value) > 0) {
					return fmt.Errorf("%w: invalid AOS rule condition", ErrInvalidConfig)
				}
			}
		}
		for key, value := range organism.InitialState {
			if !validAOSText(key, 512) || !validJSONValue(value) {
				return fmt.Errorf("%w: invalid AOS initial state", ErrInvalidConfig)
			}
		}
	}
	for _, oid := range manifest.Assemble {
		if _, exists := organisms[oid]; !exists {
			return fmt.Errorf("%w: AOS assembly references unknown organism %q", ErrInvalidConfig, oid)
		}
	}
	for _, bind := range manifest.Binds {
		consumer, consumerOK := organisms[bind.Consumer]
		provider, providerOK := organisms[bind.Provider]
		if !consumerOK || !providerOK || bind.Consumer == bind.Provider ||
			!validAOSText(bind.Contract, 256) || !validAOSVersion(bind.Version) ||
			!hasAOSContract(consumer.Contracts, bind.Contract, bind.Version, "requires") ||
			!hasAOSContract(provider.Contracts, bind.Contract, bind.Version, "provides") {
			return fmt.Errorf("%w: invalid AOS contract binding", ErrInvalidConfig)
		}
	}
	for name, surface := range manifest.Surfaces {
		if !validAOSText(name, 512) {
			return fmt.Errorf("%w: invalid AOS surface identifier", ErrInvalidConfig)
		}
		if err := validateAOSUINode(surface, 0); err != nil {
			return err
		}
	}
	if manifest.SurfaceOID != "" {
		if _, exists := manifest.Surfaces[manifest.SurfaceOID]; !exists {
			return fmt.Errorf("%w: active AOS surface is not declared", ErrInvalidConfig)
		}
	}
	for _, test := range manifest.Tests {
		if !validAOSText(test.Name, 256) || !validAOSText(test.Path, 512) ||
			(test.Op != "eq" && test.Op != "ne" && test.Op != "exists" && test.Op != "missing") ||
			!validJSONValue(test.Want) {
			return fmt.Errorf("%w: invalid AOS test case", ErrInvalidConfig)
		}
	}
	if manifest.Deploy != nil && !validAOSText(manifest.Deploy.Name, 128) {
		return fmt.Errorf("%w: invalid AOS deployment target", ErrInvalidConfig)
	}
	for key, value := range manifest.Meta {
		if !validAOSText(key, 128) || len(value) > 4096 {
			return fmt.Errorf("%w: invalid AOS metadata", ErrInvalidConfig)
		}
	}
	return nil
}

// CanonicalBytes serializes a validated manifest deterministically. Set-like
// declarations are sorted; order-sensitive rules, assembly, tests, and UI kids
// retain their declared order.
func (manifest AOSManifest) CanonicalBytes() ([]byte, error) {
	if err := manifest.Validate(); err != nil {
		return nil, err
	}
	copyManifest := cloneAOSManifest(manifest)
	for index := range copyManifest.Organisms {
		organism := &copyManifest.Organisms[index]
		sort.Strings(organism.Capabilities)
		sort.Strings(organism.Goals)
		sort.Slice(organism.Contracts, func(i, j int) bool {
			left, right := organism.Contracts[i], organism.Contracts[j]
			if left.Role != right.Role {
				return left.Role < right.Role
			}
			if left.Name != right.Name {
				return left.Name < right.Name
			}
			return left.Version < right.Version
		})
	}
	sort.Slice(copyManifest.Organisms, func(i, j int) bool {
		return copyManifest.Organisms[i].OID < copyManifest.Organisms[j].OID
	})
	sort.Slice(copyManifest.Binds, func(i, j int) bool {
		left, right := copyManifest.Binds[i], copyManifest.Binds[j]
		if left.Consumer != right.Consumer {
			return left.Consumer < right.Consumer
		}
		if left.Provider != right.Provider {
			return left.Provider < right.Provider
		}
		if left.Contract != right.Contract {
			return left.Contract < right.Contract
		}
		return left.Version < right.Version
	})
	encoded, err := json.Marshal(copyManifest)
	if err != nil {
		return nil, fmt.Errorf("per: encode AOS manifest: %w", err)
	}
	if len(encoded) > maxAOSManifestBytes {
		return nil, fmt.Errorf("%w: AOS manifest exceeds %d bytes", ErrInvalidConfig, maxAOSManifestBytes)
	}
	return encoded, nil
}

// DefinitionCID is the immutable content address of this manifest version.
// RootCID remains the persistent organism identity across definition updates.
func (manifest AOSManifest) DefinitionCID() (string, error) {
	canonical, err := manifest.CanonicalBytes()
	if err != nil {
		return "", err
	}
	return ContentCID(canonical)
}

func cloneAOSManifest(manifest AOSManifest) AOSManifest {
	cloned := manifest
	cloned.Organisms = append([]AOSOrganismDecl(nil), manifest.Organisms...)
	for index := range cloned.Organisms {
		original := manifest.Organisms[index]
		organism := &cloned.Organisms[index]
		organism.Capabilities = append([]string(nil), original.Capabilities...)
		organism.Goals = append([]string(nil), original.Goals...)
		organism.Contracts = append([]AOSContractRef(nil), original.Contracts...)
		organism.Rules = append([]AOSRule(nil), original.Rules...)
		for ruleIndex := range organism.Rules {
			organism.Rules[ruleIndex].ThenValue = append(json.RawMessage(nil), original.Rules[ruleIndex].ThenValue...)
			organism.Rules[ruleIndex].ThenOnIndeterminate = append(json.RawMessage(nil), original.Rules[ruleIndex].ThenOnIndeterminate...)
			organism.Rules[ruleIndex].When = append([]AOSCondition(nil), original.Rules[ruleIndex].When...)
			for conditionIndex := range organism.Rules[ruleIndex].When {
				organism.Rules[ruleIndex].When[conditionIndex].Value = append(json.RawMessage(nil), original.Rules[ruleIndex].When[conditionIndex].Value...)
			}
		}
		organism.InitialState = make(map[string]json.RawMessage, len(original.InitialState))
		for key, value := range original.InitialState {
			organism.InitialState[key] = append(json.RawMessage(nil), value...)
		}
		organism.Meta = cloneStringMap(original.Meta)
	}
	cloned.Assemble = append([]string(nil), manifest.Assemble...)
	cloned.Binds = append([]AOSContractBind(nil), manifest.Binds...)
	cloned.Tests = append([]AOSTestCase(nil), manifest.Tests...)
	for index := range cloned.Tests {
		cloned.Tests[index].Want = append(json.RawMessage(nil), manifest.Tests[index].Want...)
	}
	if manifest.Deploy != nil {
		deploy := *manifest.Deploy
		deploy.Devices = append([]string(nil), manifest.Deploy.Devices...)
		cloned.Deploy = &deploy
	}
	cloned.Meta = cloneStringMap(manifest.Meta)
	if manifest.Surfaces != nil {
		cloned.Surfaces = make(map[string]AOSUINode, len(manifest.Surfaces))
		for key, node := range manifest.Surfaces {
			cloned.Surfaces[key] = cloneAOSUINode(node)
		}
	}
	return cloned
}

func cloneAOSUINode(node AOSUINode) AOSUINode {
	node.Props = cloneStringMap(node.Props)
	node.Meta = cloneStringMap(node.Meta)
	node.Kids = append([]AOSUINode(nil), node.Kids...)
	for index := range node.Kids {
		node.Kids[index] = cloneAOSUINode(node.Kids[index])
	}
	return node
}

func cloneStringMap(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	cloned := make(map[string]string, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}

func validAOSText(value string, max int) bool {
	return value != "" && len(value) <= max && strings.TrimSpace(value) == value
}

func validAOSVersion(value string) bool {
	if !validAOSText(value, 64) { return false }
	for _, character := range value {
		if (character < '0' || character > '9') && character != '.' && character != '-' && character != '+' {
			return false
		}
	}
	return true
}

func validAOSOperator(value string) bool {
	switch value {
	case "eq", "ne", "gt", "gte", "lt", "lte", "exists", "missing":
		return true
	default:
		return false
	}
}

func validJSONValue(value json.RawMessage) bool {
	return len(value) > 0 && json.Valid(value)
}

func hasAOSContract(contracts []AOSContractRef, name, version, role string) bool {
	for _, contract := range contracts {
		if contract.Name == name && contract.Version == version && contract.Role == role {
			return true
		}
	}
	return false
}

func validateAOSUINode(node AOSUINode, depth int) error {
	if depth > 64 || !validAOSText(node.Type, 64) || len(node.Kids) > 4096 {
		return fmt.Errorf("%w: invalid or deeply nested AOS UI node", ErrInvalidConfig)
	}
	for key, value := range node.Props {
		if !validAOSText(key, 64) || len(value) > 1024 {
			return fmt.Errorf("%w: invalid AOS UI property", ErrInvalidConfig)
		}
	}
	for _, child := range node.Kids {
		if err := validateAOSUINode(child, depth+1); err != nil {
			return err
		}
	}
	return nil
}
