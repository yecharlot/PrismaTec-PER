// Feed-forward schema v2 is deliberately separate from ComputationalModel v1.
// It describes an immutable acyclic inference graph; it does not alter or execute
// the temporal integrate-and-fire model.
package per

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	FeedForwardModelSchemaVersion uint8 = 2
	FeedForwardProfile                  = "feed_forward"
	FeedForwardNumericAlgorithm         = "ieee754-f64-canonical-12-v1"

	MaxFeedForwardNodes      = 4096
	MaxFeedForwardSynapses   = 65536
	MaxFeedForwardInputs     = 4096
	MaxFeedForwardOutputs    = 4096
	MaxFeedForwardInDegree   = 4096
	MaxFeedForwardDepth      = 256
	MaxFeedForwardOperations = 69632
)

// FeedForwardModelV2 is not interchangeable with ComputationalModel.
// Revisions are immutable and digest-addressed independently of v1.
type FeedForwardModelV2 struct {
	SchemaVersion  uint8                  `json:"schema_version"`
	Profile        string                 `json:"profile"`
	ID             string                 `json:"id"`
	Revision       uint64                 `json:"revision"`
	PreviousDigest string                 `json:"previous_digest,omitempty"`
	Nodes          []ComputationalNode    `json:"nodes"`
	Synapses       []ComputationalSynapse `json:"synapses"`
	EvidenceCIDs   []string               `json:"evidence_cids,omitempty"`
	ContentDigest  string                 `json:"content_digest"`
}

// FeedForwardPlan is a validated deterministic topological order.
type FeedForwardPlan struct {
	NodeOrder []string
	Depth     uint16
}

func SealFeedForwardModelV2(model FeedForwardModelV2) (FeedForwardModelV2, error) {
	model.Nodes = append([]ComputationalNode(nil), model.Nodes...)
	model.Synapses = append([]ComputationalSynapse(nil), model.Synapses...)
	model.EvidenceCIDs = append([]string(nil), model.EvidenceCIDs...)
	if len(sortedUniqueModelStrings(model.EvidenceCIDs)) != len(model.EvidenceCIDs) {
		return FeedForwardModelV2{}, fmt.Errorf("per: feed-forward v2 evidence references must be unique")
	}
	sort.Slice(model.Nodes, func(i, j int) bool { return model.Nodes[i].ID < model.Nodes[j].ID })
	sort.Slice(model.Synapses, func(i, j int) bool { return model.Synapses[i].ID < model.Synapses[j].ID })
	sort.Strings(model.EvidenceCIDs)
	model.ContentDigest = ""
	if _, err := ValidateFeedForwardModelV2(model); err != nil {
		return FeedForwardModelV2{}, err
	}
	digest, err := feedForwardModelV2Digest(model)
	if err != nil {
		return FeedForwardModelV2{}, err
	}
	model.ContentDigest = digest
	return model, nil
}

func (model FeedForwardModelV2) Validate() error {
	_, err := ValidateFeedForwardModelV2(model)
	if err != nil {
		return err
	}
	digest, err := feedForwardModelV2Digest(model)
	if err != nil {
		return err
	}
	if model.ContentDigest != digest {
		return fmt.Errorf("per: feed-forward v2 content digest mismatch")
	}
	return nil
}

// ValidateFeedForwardModelV2 checks the complete bounded graph before any
// evaluator allocates execution state. The returned order is stable by node ID.
func ValidateFeedForwardModelV2(model FeedForwardModelV2) (FeedForwardPlan, error) {
	fail := func(format string, args ...any) (FeedForwardPlan, error) {
		return FeedForwardPlan{}, fmt.Errorf("per: feed-forward v2: "+format, args...)
	}
	if model.SchemaVersion != FeedForwardModelSchemaVersion || model.Profile != FeedForwardProfile ||
		strings.TrimSpace(model.ID) == "" || model.ID != strings.TrimSpace(model.ID) || model.Revision == 0 {
		return fail("unsupported schema/profile or invalid identity")
	}
	if model.Revision == 1 && model.PreviousDigest != "" {
		return fail("initial revision cannot have a previous digest")
	}
	if model.Revision > 1 && !validSHA256Digest(model.PreviousDigest) {
		return fail("later revision requires a valid previous digest")
	}
	if len(model.Nodes) == 0 || len(model.Nodes) > MaxFeedForwardNodes ||
		len(model.Synapses) > MaxFeedForwardSynapses ||
		len(model.Nodes)+len(model.Synapses) > MaxFeedForwardOperations {
		return fail("node, synapse, or operation limit exceeded")
	}

	nodes := make(map[string]ComputationalNode, len(model.Nodes))
	inputs, outputs := make([]string, 0), make([]string, 0)
	for _, node := range model.Nodes {
		if node.ID == "" || node.ID != strings.TrimSpace(node.ID) {
			return fail("node ID is empty or not canonical")
		}
		if _, exists := nodes[node.ID]; exists {
			return fail("duplicate node %q", node.ID)
		}
		switch node.Role {
		case ComputationalInput:
			inputs = append(inputs, node.ID)
			if node.Activation != ActivationIdentity {
				return fail("input node %q must use identity activation", node.ID)
			}
		case ComputationalHidden, ComputationalOutput:
			if node.Activation != ActivationIdentity && node.Activation != ActivationSigmoid &&
				node.Activation != ActivationTanh && node.Activation != ActivationReLU {
				return fail("node %q has unsupported activation", node.ID)
			}
			if node.Role == ComputationalOutput {
				outputs = append(outputs, node.ID)
			}
		default:
			return fail("node %q has invalid role", node.ID)
		}
		nodes[node.ID] = node
	}
	if len(inputs) == 0 || len(outputs) == 0 ||
		len(inputs) > MaxFeedForwardInputs || len(outputs) > MaxFeedForwardOutputs {
		return fail("input/output count is empty or exceeds limits")
	}

	indegree := make(map[string]int, len(nodes))
	outgoing := make(map[string][]string, len(nodes))
	incoming := make(map[string][]string, len(nodes))
	edgeIDs := make(map[string]struct{}, len(model.Synapses))
	edges := make(map[string]struct{}, len(model.Synapses))
	for _, edge := range model.Synapses {
		if edge.ID == "" || edge.ID != strings.TrimSpace(edge.ID) {
			return fail("synapse ID is empty or not canonical")
		}
		if _, ok := edgeIDs[edge.ID]; ok {
			return fail("duplicate synapse ID %q", edge.ID)
		}
		edgeIDs[edge.ID] = struct{}{}
		from, fromOK := nodes[edge.From]
		to, toOK := nodes[edge.To]
		if !fromOK || !toOK || edge.From == edge.To || from.Role == ComputationalOutput || to.Role == ComputationalInput {
			return fail("synapse %q has invalid endpoints or direction", edge.ID)
		}
		if math.IsNaN(edge.Weight) || math.IsInf(edge.Weight, 0) || edge.Weight < 0 || edge.Weight > 1 {
			return fail("synapse %q weight must be finite and in [0,1]", edge.ID)
		}
		key := edge.From + "\x00" + edge.To
		if _, ok := edges[key]; ok {
			return fail("duplicate directed edge %q -> %q", edge.From, edge.To)
		}
		edges[key] = struct{}{}
		indegree[edge.To]++
		if indegree[edge.To] > MaxFeedForwardInDegree {
			return fail("in-degree limit exceeded at %q", edge.To)
		}
		outgoing[edge.From] = append(outgoing[edge.From], edge.To)
		incoming[edge.To] = append(incoming[edge.To], edge.From)
	}
	for id := range outgoing {
		sort.Strings(outgoing[id])
	}
	for id := range incoming {
		sort.Strings(incoming[id])
	}

	// Kahn's algorithm with a sorted ready queue gives a stable order.
	remaining := make(map[string]int, len(indegree))
	ready := make([]string, 0)
	for id := range nodes {
		remaining[id] = indegree[id]
		if indegree[id] == 0 {
			ready = append(ready, id)
		}
	}
	sort.Strings(ready)
	order := make([]string, 0, len(nodes))
	depths := make(map[string]int, len(nodes))
	maxDepth := 0
	for _, id := range inputs {
		depths[id] = 1
	}
	for len(ready) > 0 {
		id := ready[0]
		ready = ready[1:]
		order = append(order, id)
		if depths[id] > maxDepth {
			maxDepth = depths[id]
		}
		for _, next := range outgoing[id] {
			if depths[next] < depths[id]+1 {
				depths[next] = depths[id] + 1
			}
			remaining[next]--
			if remaining[next] == 0 {
				ready = append(ready, next)
				sort.Strings(ready)
			}
		}
	}
	if len(order) != len(nodes) {
		return fail("graph contains a cycle")
	}
	if maxDepth > MaxFeedForwardDepth {
		return fail("topological depth exceeds %d", MaxFeedForwardDepth)
	}

	// Every node must lie on at least one input-to-output path.
	reachable := make(map[string]bool, len(nodes))
	queue := append([]string(nil), inputs...)
	for _, id := range queue {
		reachable[id] = true
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, next := range outgoing[id] {
			if !reachable[next] {
				reachable[next] = true
				queue = append(queue, next)
			}
		}
	}
	canReachOutput := make(map[string]bool, len(nodes))
	queue = append(queue[:0], outputs...)
	for _, id := range queue {
		canReachOutput[id] = true
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, prev := range incoming[id] {
			if !canReachOutput[prev] {
				canReachOutput[prev] = true
				queue = append(queue, prev)
			}
		}
	}
	for id := range nodes {
		if !reachable[id] || !canReachOutput[id] {
			return fail("node %q is not on an input-to-output path", id)
		}
	}
	if len(sortedUniqueModelStrings(model.EvidenceCIDs)) != len(model.EvidenceCIDs) {
		return fail("evidence references must be unique")
	}
	for _, cid := range model.EvidenceCIDs {
		if strings.TrimSpace(cid) == "" {
			return fail("evidence reference cannot be empty")
		}
	}
	return FeedForwardPlan{NodeOrder: order, Depth: uint16(maxDepth)}, nil
}

func feedForwardModelV2Digest(model FeedForwardModelV2) (string, error) {
	model.ContentDigest = ""
	model.Nodes = append([]ComputationalNode(nil), model.Nodes...)
	model.Synapses = append([]ComputationalSynapse(nil), model.Synapses...)
	model.EvidenceCIDs = append([]string(nil), model.EvidenceCIDs...)
	sort.Slice(model.Nodes, func(i, j int) bool { return model.Nodes[i].ID < model.Nodes[j].ID })
	sort.Slice(model.Synapses, func(i, j int) bool { return model.Synapses[i].ID < model.Synapses[j].ID })
	sort.Strings(model.EvidenceCIDs)
	encoded, err := json.Marshal(model)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}
