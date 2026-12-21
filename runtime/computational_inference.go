package per

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
)

type ComputationalNodeEvaluation struct {
	NodeID        string                `json:"node_id"`
	Role          ComputationalNodeRole `json:"role"`
	WeightedInput float64               `json:"weighted_input"`
	Activation    float64               `json:"activation"`
}

// ComputationalInferenceResult is a deterministic, read-only evaluation trace.
// It is not a training update and does not mutate or commit PER state.
type ComputationalInferenceResult struct {
	ModelID       string                           `json:"model_id"`
	ModelRevision uint64                           `json:"model_revision"`
	ModelDigest   string                           `json:"model_digest"`
	Inputs        map[string]float64               `json:"inputs"`
	Outputs       map[string]float64               `json:"outputs"`
	Trace         []ComputationalNodeEvaluation    `json:"trace"`
	Digest        string                           `json:"digest"`
}

// EvaluateComputationalModel evaluates a validated feed-forward DAG. It requires
// exactly one finite value for each input node, computes nodes in deterministic
// topological order, and rejects cycles instead of silently guessing an order.
func EvaluateComputationalModel(model ComputationalModel, inputs map[string]float64) (ComputationalInferenceResult, error) {
	if err := model.Validate(); err != nil {
		return ComputationalInferenceResult{}, err
	}
	nodes := make(map[string]ComputationalNode, len(model.Nodes))
	indegree := make(map[string]int, len(model.Nodes))
	incoming := make(map[string][]ComputationalSynapse, len(model.Nodes))
	outgoing := make(map[string][]ComputationalSynapse, len(model.Nodes))
	inputIDs := make([]string, 0)
	outputCount := 0
	for _, node := range model.Nodes {
		nodes[node.ID] = node
		indegree[node.ID] = 0
		if node.Role == ComputationalInput {
			inputIDs = append(inputIDs, node.ID)
		}
		if node.Role == ComputationalOutput {
			outputCount++
		}
	}
	if len(inputIDs) == 0 || outputCount == 0 {
		return ComputationalInferenceResult{}, fmt.Errorf("per: inference requires at least one input and one output node")
	}
	sort.Strings(inputIDs)
	if len(inputs) != len(inputIDs) {
		return ComputationalInferenceResult{}, fmt.Errorf("per: inference requires exactly %d input values", len(inputIDs))
	}
	inputCopy := make(map[string]float64, len(inputs))
	for _, id := range inputIDs {
		value, exists := inputs[id]
		if !exists {
			return ComputationalInferenceResult{}, fmt.Errorf("per: missing input value for node %q", id)
		}
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return ComputationalInferenceResult{}, fmt.Errorf("per: input value for node %q must be finite", id)
		}
		inputCopy[id] = value
	}
	for id := range inputs {
		if _, exists := nodes[id]; !exists || nodes[id].Role != ComputationalInput {
			return ComputationalInferenceResult{}, fmt.Errorf("per: unexpected input value for node %q", id)
		}
	}
	synapses := append([]ComputationalSynapse(nil), model.Synapses...)
	sort.Slice(synapses, func(i, j int) bool {
		if synapses[i].From != synapses[j].From {
			return synapses[i].From < synapses[j].From
		}
		if synapses[i].To != synapses[j].To {
			return synapses[i].To < synapses[j].To
		}
		return synapses[i].ID < synapses[j].ID
	})
	for _, synapse := range synapses {
		incoming[synapse.To] = append(incoming[synapse.To], synapse)
		outgoing[synapse.From] = append(outgoing[synapse.From], synapse)
		indegree[synapse.To]++
	}
	queue := make([]string, 0, len(nodes))
	for id, degree := range indegree {
		if degree == 0 {
			queue = append(queue, id)
		}
	}
	sort.Strings(queue)
	order := make([]string, 0, len(nodes))
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		order = append(order, id)
		for _, edge := range outgoing[id] {
			indegree[edge.To]--
			if indegree[edge.To] == 0 {
				position := sort.SearchStrings(queue, edge.To)
				queue = append(queue, "")
				copy(queue[position+1:], queue[position:])
				queue[position] = edge.To
			}
		}
	}
	if len(order) != len(nodes) {
		return ComputationalInferenceResult{}, fmt.Errorf("per: feed-forward inference does not accept cyclic model topology")
	}
	values := make(map[string]float64, len(nodes))
	trace := make([]ComputationalNodeEvaluation, 0, len(nodes))
	outputs := make(map[string]float64, outputCount)
	for _, id := range order {
		node := nodes[id]
		weightedInput := 0.0
		if node.Role == ComputationalInput {
			weightedInput = inputCopy[id]
		} else {
			for _, edge := range incoming[id] {
				weightedInput += values[edge.From] * edge.Weight
			}
		}
		if math.IsNaN(weightedInput) || math.IsInf(weightedInput, 0) {
			return ComputationalInferenceResult{}, fmt.Errorf("per: non-finite weighted input at node %q", id)
		}
		activation, err := evaluateComputationalActivation(node.Activation, weightedInput)
		if err != nil {
			return ComputationalInferenceResult{}, fmt.Errorf("per: evaluate node %q: %w", id, err)
		}
		if math.IsNaN(activation) || math.IsInf(activation, 0) {
			return ComputationalInferenceResult{}, fmt.Errorf("per: non-finite activation at node %q", id)
		}
		values[id] = activation
		trace = append(trace, ComputationalNodeEvaluation{
			NodeID: id, Role: node.Role, WeightedInput: weightedInput, Activation: activation,
		})
		if node.Role == ComputationalOutput {
			outputs[id] = activation
		}
	}
	result := ComputationalInferenceResult{
		ModelID: model.ID, ModelRevision: model.Revision, ModelDigest: model.ContentDigest,
		Inputs: inputCopy, Outputs: outputs, Trace: trace,
	}
	encoded, err := json.Marshal(struct {
		ModelID       string                        `json:"model_id"`
		ModelRevision uint64                        `json:"model_revision"`
		ModelDigest   string                        `json:"model_digest"`
		Inputs        map[string]float64            `json:"inputs"`
		Outputs       map[string]float64            `json:"outputs"`
		Trace         []ComputationalNodeEvaluation `json:"trace"`
	}{result.ModelID, result.ModelRevision, result.ModelDigest, result.Inputs, result.Outputs, result.Trace})
	if err != nil {
		return ComputationalInferenceResult{}, err
	}
	digest := sha256.Sum256(encoded)
	result.Digest = hex.EncodeToString(digest[:])
	return result, nil
}

func evaluateComputationalActivation(activation ComputationalActivation, value float64) (float64, error) {
	switch activation {
	case ActivationIdentity:
		return value, nil
	case ActivationSigmoid:
		if value >= 0 {
			z := math.Exp(-value)
			return 1 / (1 + z), nil
		}
		z := math.Exp(value)
		return z / (1 + z), nil
	case ActivationTanh:
		return math.Tanh(value), nil
	case ActivationReLU:
		if value > 0 {
			return value, nil
		}
		return 0, nil
	default:
		return 0, fmt.Errorf("unsupported activation %q", activation)
	}
}
