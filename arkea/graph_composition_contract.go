package arkea

import (
	"fmt"
	"sort"
	"strings"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

const (
	maxGraphCompositionComponents  = 64
	maxGraphCompositionBindings    = 256
	maxGraphCompositionPorts       = 256
	maxGraphCompositionConstraints = 128
)

// GraphCompositionPort is the graph-composition view of a capability port.
type GraphCompositionPort = CapabilityPort

// GraphCompositionComponent declares the typed interface of one child capability.
type GraphCompositionComponent struct {
	CapabilityID string                 `json:"capability_id"`
	SourceRef    GraphObjectRef         `json:"source_ref"`
	Inputs       []GraphCompositionPort `json:"inputs,omitempty"`
	Outputs      []GraphCompositionPort `json:"outputs,omitempty"`
}

// GraphCompositionBinding connects an output to an input. An empty
// FromCapabilityID denotes a parent input; an empty ToCapabilityID denotes
// a parent output. The corresponding port ID is resolved at that boundary.
type GraphCompositionBinding struct {
	FromCapabilityID string `json:"from_capability_id,omitempty"`
	FromPortID       string `json:"from_port_id"`
	ToCapabilityID   string `json:"to_capability_id,omitempty"`
	ToPortID         string `json:"to_port_id"`
}

// GraphCompositionContract makes the proposed parent/child interface explicit.
// It does not infer ports from natural-language descriptions.
type GraphCompositionContract struct {
	ParentCapabilityID     string                      `json:"parent_capability_id"`
	ParentInputs           []GraphCompositionPort      `json:"parent_inputs,omitempty"`
	ParentOutputs          []GraphCompositionPort      `json:"parent_outputs"`
	Components             []GraphCompositionComponent `json:"components"`
	Bindings               []GraphCompositionBinding   `json:"bindings"`
	RequiredConstraintIDs  []string                    `json:"required_constraint_ids,omitempty"`
	PreservedConstraintIDs []string                    `json:"preserved_constraint_ids,omitempty"`
}

// GraphCompositionAssessment is a structural result. True means only that
// the declared typed interfaces are completely and consistently wired.
type GraphCompositionAssessment struct {
	Value              per.ZyrionValue `json:"value"`
	Complete           bool            `json:"complete"`
	ConnectedInputs    int             `json:"connected_inputs"`
	ConnectedOutputs   int             `json:"connected_outputs"`
	MissingBindings    []string        `json:"missing_bindings,omitempty"`
	MissingConstraints []string        `json:"missing_constraints,omitempty"`
	Violations         []string        `json:"violations,omitempty"`
	Explanation        string          `json:"explanation"`
}

// ValidateGraphComposition checks typed wiring, required boundary coverage,
// type compatibility, cycle freedom, and preservation of declared constraints.
// Missing links are Indeterminate; contradictory wiring is False.
func ValidateGraphComposition(contract GraphCompositionContract) (GraphCompositionAssessment, error) {
	result := GraphCompositionAssessment{Value: per.ZyrionIndeterminate}
	if strings.TrimSpace(contract.ParentCapabilityID) == "" || contract.ParentCapabilityID != strings.TrimSpace(contract.ParentCapabilityID) || len(contract.Components) < 2 || len(contract.Components) > maxGraphCompositionComponents || len(contract.Bindings) > maxGraphCompositionBindings || len(contract.RequiredConstraintIDs) > maxGraphCompositionConstraints || len(contract.PreservedConstraintIDs) > maxGraphCompositionConstraints {
		return result, fmt.Errorf("arkea: invalid composition identity or resource budget")
	}
	parentInputs, err := indexCompositionPorts(contract.ParentInputs, "parent input")
	if err != nil {
		return result, err
	}
	parentOutputs, err := indexCompositionPorts(contract.ParentOutputs, "parent output")
	if err != nil {
		return result, err
	}
	portCount := len(contract.ParentInputs) + len(contract.ParentOutputs)
	for _, component := range contract.Components {
		portCount += len(component.Inputs) + len(component.Outputs)
	}
	if portCount > maxGraphCompositionPorts {
		return result, fmt.Errorf("arkea: composition exceeds the %d-port bound", maxGraphCompositionPorts)
	}
	if len(parentOutputs) == 0 {
		return result, fmt.Errorf("arkea: composition requires at least one declared parent output")
	}
	requiredParentOutputs := 0
	for _, port := range parentOutputs {
		if port.Required {
			requiredParentOutputs++
		}
	}
	if requiredParentOutputs == 0 {
		return result, fmt.Errorf("arkea: composition requires at least one required parent output")
	}
	components := make(map[string]GraphCompositionComponent, len(contract.Components))
	inputs := make(map[string]map[string]GraphCompositionPort, len(contract.Components))
	outputs := make(map[string]map[string]GraphCompositionPort, len(contract.Components))
	for _, component := range contract.Components {
		id := strings.TrimSpace(component.CapabilityID)
		if id == "" || id != component.CapabilityID {
			return result, fmt.Errorf("arkea: composition component has empty capability ID")
		}
		if _, exists := components[id]; exists {
			return result, fmt.Errorf("arkea: duplicate composition component %q", id)
		}
		in, err := indexCompositionPorts(component.Inputs, "component input")
		if err != nil {
			return result, fmt.Errorf("arkea: component %q: %w", id, err)
		}
		out, err := indexCompositionPorts(component.Outputs, "component output")
		if err != nil {
			return result, fmt.Errorf("arkea: component %q: %w", id, err)
		}
		components[id], inputs[id], outputs[id] = component, in, out
	}
	requiredInputBindings := make(map[string]int)
	requiredOutputBindings := make(map[string]int)
	parentInputUse := make(map[string]int)
	parentOutputUse := make(map[string]int)
	seenBindings := make(map[string]struct{})
	adjacency := make(map[string][]string)
	entryComponents := make(map[string]struct{})
	exitComponents := make(map[string]struct{})
	for _, binding := range contract.Bindings {
		key := binding.FromCapabilityID + "|" + binding.FromPortID + "->" + binding.ToCapabilityID + "|" + binding.ToPortID
		if _, exists := seenBindings[key]; exists {
			return result, fmt.Errorf("arkea: duplicate composition binding %q", key)
		}
		seenBindings[key] = struct{}{}
		if strings.TrimSpace(binding.FromPortID) == "" || strings.TrimSpace(binding.ToPortID) == "" {
			return result, fmt.Errorf("arkea: composition binding requires source and target port IDs")
		}
		var source GraphCompositionPort
		if binding.FromCapabilityID == "" {
			var ok bool
			source, ok = parentInputs[binding.FromPortID]
			if !ok {
				return result, fmt.Errorf("arkea: binding references unknown parent input %q", binding.FromPortID)
			}
			parentInputUse[binding.FromPortID]++
		} else {
			if _, ok := components[binding.FromCapabilityID]; !ok {
				return result, fmt.Errorf("arkea: binding references unknown source component %q", binding.FromCapabilityID)
			}
			var ok bool
			source, ok = outputs[binding.FromCapabilityID][binding.FromPortID]
			if !ok {
				return result, fmt.Errorf("arkea: binding references unknown output %s.%s", binding.FromCapabilityID, binding.FromPortID)
			}
			requiredOutputBindings[binding.FromCapabilityID+"|"+binding.FromPortID]++
		}
		var target GraphCompositionPort
		if binding.ToCapabilityID == "" {
			var ok bool
			target, ok = parentOutputs[binding.ToPortID]
			if !ok {
				return result, fmt.Errorf("arkea: binding references unknown parent output %q", binding.ToPortID)
			}
			parentOutputUse[binding.ToPortID]++
		} else {
			if _, ok := components[binding.ToCapabilityID]; !ok {
				return result, fmt.Errorf("arkea: binding references unknown target component %q", binding.ToCapabilityID)
			}
			var ok bool
			target, ok = inputs[binding.ToCapabilityID][binding.ToPortID]
			if !ok {
				return result, fmt.Errorf("arkea: binding references unknown input %s.%s", binding.ToCapabilityID, binding.ToPortID)
			}
			requiredInputBindings[binding.ToCapabilityID+"|"+binding.ToPortID]++
			if binding.FromCapabilityID != "" {
				adjacency[binding.FromCapabilityID] = append(adjacency[binding.FromCapabilityID], binding.ToCapabilityID)
			}
		}
		if binding.FromCapabilityID == "" && binding.ToCapabilityID != "" {
			entryComponents[binding.ToCapabilityID] = struct{}{}
		}
		if binding.FromCapabilityID != "" && binding.ToCapabilityID == "" {
			exitComponents[binding.FromCapabilityID] = struct{}{}
		}
		if source.DataType != target.DataType {
			result.Value = per.ZyrionFalse
			result.Violations = append(result.Violations, fmt.Sprintf("incompatible binding types %q -> %q", source.DataType, target.DataType))
			result.Explanation = "The proposed composition connects incompatible data types."
			return result, nil
		}
		if binding.ToCapabilityID != "" && requiredInputBindings[binding.ToCapabilityID+"|"+binding.ToPortID] > 1 {
			result.Value = per.ZyrionFalse
			result.Violations = append(result.Violations, "component input has multiple drivers: "+binding.ToCapabilityID+"."+binding.ToPortID)
			result.Explanation = "A child input has conflicting sources."
			return result, nil
		}
		if binding.ToCapabilityID == "" && parentOutputUse[binding.ToPortID] > 1 {
			result.Value = per.ZyrionFalse
			result.Violations = append(result.Violations, "parent output has multiple drivers: "+binding.ToPortID)
			result.Explanation = "A parent output has conflicting sources."
			return result, nil
		}
		if binding.ToCapabilityID != "" {
			result.ConnectedInputs++
		} else {
			result.ConnectedOutputs++
		}
	}
	for componentID, ports := range inputs {
		for portID, port := range ports {
			if port.Required && requiredInputBindings[componentID+"|"+portID] == 0 {
				result.MissingBindings = append(result.MissingBindings, componentID+"."+portID)
			}
		}
	}
	for componentID, ports := range outputs {
		for portID, port := range ports {
			if port.Required && requiredOutputBindings[componentID+"|"+portID] == 0 {
				result.MissingBindings = append(result.MissingBindings, "component-output."+componentID+"."+portID)
			}
		}
	}
	for portID, port := range parentInputs {
		if port.Required && parentInputUse[portID] == 0 {
			result.MissingBindings = append(result.MissingBindings, "parent-input."+portID)
		}
	}
	for portID, port := range parentOutputs {
		if port.Required && parentOutputUse[portID] == 0 {
			result.MissingBindings = append(result.MissingBindings, "parent-output."+portID)
		}
	}
	requiredConstraints, err := normalizedIDs(contract.RequiredConstraintIDs, "required constraint")
	if err != nil {
		return result, err
	}
	preservedConstraints, err := normalizedIDs(contract.PreservedConstraintIDs, "preserved constraint")
	if err != nil {
		return result, err
	}
	preserved := make(map[string]struct{}, len(preservedConstraints))
	for _, id := range preservedConstraints {
		preserved[id] = struct{}{}
	}
	for _, id := range requiredConstraints {
		if _, ok := preserved[id]; !ok {
			result.MissingConstraints = append(result.MissingConstraints, id)
		}
	}
	if hasCompositionCycle(components, adjacency) {
		result.Value = per.ZyrionFalse
		result.Violations = append(result.Violations, "child capability dependency graph contains a cycle")
		result.Explanation = "The proposed composition contains a cyclic dependency."
		return result, nil
	}
	reverse := make(map[string][]string)
	for source, targets := range adjacency {
		for _, target := range targets {
			reverse[target] = append(reverse[target], source)
		}
	}
	forwardReachable := reachableCompositionComponents(entryComponents, adjacency)
	backwardReachable := reachableCompositionComponents(exitComponents, reverse)
	for componentID := range components {
		_, fromParent := forwardReachable[componentID]
		_, toParent := backwardReachable[componentID]
		if !fromParent || !toParent {
			result.MissingBindings = append(result.MissingBindings, "component-not-on-parent-flow."+componentID)
		}
	}
	sort.Strings(result.MissingBindings)
	sort.Strings(result.MissingConstraints)
	if len(result.MissingBindings) > 0 || len(result.MissingConstraints) > 0 {
		result.Explanation = "The declared composition is incomplete; required interfaces or constraints remain unaccounted for."
		return result, nil
	}
	result.Value = per.ZyrionTrue
	result.Complete = true
	result.Explanation = "All declared required inputs and outputs are wired with matching types, dependencies are acyclic, and required constraints are preserved. This is structural validation only."
	return result, nil
}

func indexCompositionPorts(ports []GraphCompositionPort, label string) (map[string]GraphCompositionPort, error) {
	index := make(map[string]GraphCompositionPort, len(ports))
	for _, port := range ports {
		id := strings.TrimSpace(port.ID)
		dataType := strings.TrimSpace(port.DataType)
		if id == "" || dataType == "" || id != port.ID || dataType != port.DataType {
			return nil, fmt.Errorf("arkea: %s requires normalized ID and data type", label)
		}
		if _, exists := index[id]; exists {
			return nil, fmt.Errorf("arkea: duplicate %s ID %q", label, id)
		}
		index[id] = port
	}
	return index, nil
}

func normalizedIDs(values []string, label string) ([]string, error) {
	seen := make(map[string]struct{}, len(values))
	out := append([]string(nil), values...)
	for _, value := range out {
		if strings.TrimSpace(value) == "" || value != strings.TrimSpace(value) {
			return nil, fmt.Errorf("arkea: %s ID is empty or not normalized", label)
		}
		if _, exists := seen[value]; exists {
			return nil, fmt.Errorf("arkea: duplicate %s ID %q", label, value)
		}
		seen[value] = struct{}{}
	}
	sort.Strings(out)
	return out, nil
}

func hasCompositionCycle(components map[string]GraphCompositionComponent, adjacency map[string][]string) bool {
	state := make(map[string]uint8, len(components))
	var visit func(string) bool
	visit = func(id string) bool {
		if state[id] == 1 {
			return true
		}
		if state[id] == 2 {
			return false
		}
		state[id] = 1
		for _, next := range adjacency[id] {
			if visit(next) {
				return true
			}
		}
		state[id] = 2
		return false
	}
	ids := make([]string, 0, len(components))
	for id := range components {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if visit(id) {
			return true
		}
	}
	return false
}

// ValidateGraphCompositionForProposal binds a supplied typed composition
// contract to the exact parent and child capability IDs in a graph proposal.
// The port schemas remain explicit caller input until capabilities carry
// machine-readable port contracts themselves.
func ValidateGraphCompositionForProposal(proposal GraphDecompositionProposal, contract GraphCompositionContract) (GraphCompositionAssessment, error) {
	if proposal.NeedID == "" || len(proposal.Components) != 2 ||
		contract.ParentCapabilityID != proposal.ProposedCapability.ID {
		return GraphCompositionAssessment{Value: per.ZyrionIndeterminate}, fmt.Errorf("arkea: composition contract does not identify the proposed parent capability")
	}
	expected := make(map[string]GraphObjectRef, len(proposal.Components))
	for _, component := range proposal.Components {
		id := component.Capability.ID
		if strings.TrimSpace(id) == "" {
			return GraphCompositionAssessment{Value: per.ZyrionIndeterminate}, fmt.Errorf("arkea: graph proposal contains an empty child capability ID")
		}
		if _, exists := expected[id]; exists {
			return GraphCompositionAssessment{Value: per.ZyrionIndeterminate}, fmt.Errorf("arkea: graph proposal repeats child capability %q", id)
		}
		expected[id] = component.AbstractionRef
	}
	if len(contract.Components) != len(expected) {
		return GraphCompositionAssessment{Value: per.ZyrionIndeterminate}, fmt.Errorf("arkea: composition contract child count does not match graph proposal")
	}
	for _, component := range contract.Components {
		expectedRef, exists := expected[component.CapabilityID]
		if !exists {
			return GraphCompositionAssessment{Value: per.ZyrionIndeterminate}, fmt.Errorf("arkea: composition contract references child capability %q outside the graph proposal", component.CapabilityID)
		}
		if component.SourceRef != expectedRef {
			return GraphCompositionAssessment{Value: per.ZyrionIndeterminate}, fmt.Errorf("arkea: composition contract source reference does not match child capability %q", component.CapabilityID)
		}
		var sourceInterface *CapabilityInterface
		for i := range proposal.Components {
			if proposal.Components[i].Capability.ID == component.CapabilityID {
				for j := range proposal.Components[i].SourceAbstraction.CapabilityInterfaces {
					if proposal.Components[i].SourceAbstraction.CapabilityInterfaces[j].CapabilityID == component.CapabilityID {
						sourceInterface = &proposal.Components[i].SourceAbstraction.CapabilityInterfaces[j]
						break
					}
				}
				break
			}
		}
		if sourceInterface == nil {
			return GraphCompositionAssessment{Value: per.ZyrionIndeterminate}, fmt.Errorf("arkea: source abstraction %q has no typed interface for capability %q", component.SourceRef.ObjectID, component.CapabilityID)
		}
		if !equalCapabilityPorts(component.Inputs, sourceInterface.Inputs) || !equalCapabilityPorts(component.Outputs, sourceInterface.Outputs) {
			return GraphCompositionAssessment{Value: per.ZyrionIndeterminate}, fmt.Errorf("arkea: composition contract ports differ from immutable source interface for capability %q", component.CapabilityID)
		}
		delete(expected, component.CapabilityID)
	}
	if len(expected) != 0 {
		return GraphCompositionAssessment{Value: per.ZyrionIndeterminate}, fmt.Errorf("arkea: composition contract omits graph proposal child capabilities")
	}
	return ValidateGraphComposition(contract)
}

func reachableCompositionComponents(starts map[string]struct{}, adjacency map[string][]string) map[string]struct{} {
	reached := make(map[string]struct{}, len(starts))
	queue := make([]string, 0, len(starts))
	for id := range starts {
		reached[id] = struct{}{}
		queue = append(queue, id)
	}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, next := range adjacency[current] {
			if _, exists := reached[next]; exists {
				continue
			}
			reached[next] = struct{}{}
			queue = append(queue, next)
		}
	}
	return reached
}

// canonicalGraphCompositionContract sorts set-like contract collections so
// semantically identical declarations produce the same persisted fingerprint.
func canonicalGraphCompositionContract(contract GraphCompositionContract) GraphCompositionContract {
	contract.ParentInputs = append([]GraphCompositionPort(nil), contract.ParentInputs...)
	contract.ParentOutputs = append([]GraphCompositionPort(nil), contract.ParentOutputs...)
	contract.Components = append([]GraphCompositionComponent(nil), contract.Components...)
	contract.Bindings = append([]GraphCompositionBinding(nil), contract.Bindings...)
	contract.RequiredConstraintIDs = canonicalStrings(contract.RequiredConstraintIDs)
	contract.PreservedConstraintIDs = canonicalStrings(contract.PreservedConstraintIDs)
	sort.Slice(contract.ParentInputs, func(i, j int) bool { return contract.ParentInputs[i].ID < contract.ParentInputs[j].ID })
	sort.Slice(contract.ParentOutputs, func(i, j int) bool { return contract.ParentOutputs[i].ID < contract.ParentOutputs[j].ID })
	for i := range contract.Components {
		contract.Components[i].Inputs = append([]GraphCompositionPort(nil), contract.Components[i].Inputs...)
		contract.Components[i].Outputs = append([]GraphCompositionPort(nil), contract.Components[i].Outputs...)
		sort.Slice(contract.Components[i].Inputs, func(a, b int) bool { return contract.Components[i].Inputs[a].ID < contract.Components[i].Inputs[b].ID })
		sort.Slice(contract.Components[i].Outputs, func(a, b int) bool {
			return contract.Components[i].Outputs[a].ID < contract.Components[i].Outputs[b].ID
		})
	}
	sort.Slice(contract.Components, func(i, j int) bool { return contract.Components[i].CapabilityID < contract.Components[j].CapabilityID })
	sort.Slice(contract.Bindings, func(i, j int) bool {
		left, right := contract.Bindings[i], contract.Bindings[j]
		leftKey := left.FromCapabilityID + "|" + left.FromPortID + "|" + left.ToCapabilityID + "|" + left.ToPortID
		rightKey := right.FromCapabilityID + "|" + right.FromPortID + "|" + right.ToCapabilityID + "|" + right.ToPortID
		return leftKey < rightKey
	})
	return contract
}

// GraphCompositionContractFromProposal constructs child interfaces from the
// immutable abstraction descriptors already carried by the graph proposal.
// The caller still supplies the parent boundary and explicit dataflow bindings.
func GraphCompositionContractFromProposal(proposal GraphDecompositionProposal, parentInputs, parentOutputs []GraphCompositionPort, bindings []GraphCompositionBinding, requiredConstraints, preservedConstraints []string) (GraphCompositionContract, error) {
	if proposal.NeedID == "" || len(proposal.Components) != 2 {
		return GraphCompositionContract{}, fmt.Errorf("arkea: graph proposal requires exactly two source capabilities")
	}
	contract := GraphCompositionContract{
		ParentCapabilityID:     proposal.ProposedCapability.ID,
		ParentInputs:           append([]GraphCompositionPort(nil), parentInputs...),
		ParentOutputs:          append([]GraphCompositionPort(nil), parentOutputs...),
		Bindings:               append([]GraphCompositionBinding(nil), bindings...),
		RequiredConstraintIDs:  append([]string(nil), requiredConstraints...),
		PreservedConstraintIDs: append([]string(nil), preservedConstraints...),
	}
	seen := make(map[string]struct{}, len(proposal.Components))
	for _, match := range proposal.Components {
		capabilityID := match.Capability.ID
		if _, exists := seen[capabilityID]; exists {
			return GraphCompositionContract{}, fmt.Errorf("arkea: duplicate child capability ID %q", capabilityID)
		}
		seen[capabilityID] = struct{}{}
		var sourceInterface *CapabilityInterface
		for i := range match.SourceAbstraction.CapabilityInterfaces {
			if match.SourceAbstraction.CapabilityInterfaces[i].CapabilityID == capabilityID {
				sourceInterface = &match.SourceAbstraction.CapabilityInterfaces[i]
				break
			}
		}
		if sourceInterface == nil {
			return GraphCompositionContract{}, fmt.Errorf("arkea: source abstraction %q has no typed interface for capability %q", match.AbstractionRef.ObjectID, capabilityID)
		}
		contract.Components = append(contract.Components, GraphCompositionComponent{
			CapabilityID: capabilityID,
			SourceRef:    match.AbstractionRef,
			Inputs:       append([]GraphCompositionPort(nil), sourceInterface.Inputs...),
			Outputs:      append([]GraphCompositionPort(nil), sourceInterface.Outputs...),
		})
	}
	return canonicalGraphCompositionContract(contract), nil
}

func equalCapabilityPorts(left, right []CapabilityPort) bool {
	if len(left) != len(right) {
		return false
	}
	leftCopy := append([]CapabilityPort(nil), left...)
	rightCopy := append([]CapabilityPort(nil), right...)
	sort.Slice(leftCopy, func(i, j int) bool { return leftCopy[i].ID < leftCopy[j].ID })
	sort.Slice(rightCopy, func(i, j int) bool { return rightCopy[i].ID < rightCopy[j].ID })
	for i := range leftCopy {
		if leftCopy[i] != rightCopy[i] {
			return false
		}
	}
	return true
}
