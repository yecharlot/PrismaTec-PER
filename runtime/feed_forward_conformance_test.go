package per

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"testing"
)

// This evaluator exists only in tests. It is a conformance probe, not a runtime
// capability and cannot be called by PER entities or ARKEA.
type ffConformanceValue struct {
	NodeID string  `json:"node_id"`
	Value  float64 `json:"value"`
}

type ffConformanceInput struct {
	NodeID string  `json:"node_id"`
	Value  float64 `json:"value"`
}

type ffConformanceResult struct {
	ModelDigest string               `json:"model_digest"`
	Profile     string               `json:"profile"`
	Algorithm   string               `json:"algorithm"`
	InputDigest string               `json:"input_digest"`
	Outputs     []ffConformanceValue `json:"outputs"`
	Digest      string               `json:"digest"`
}

func ffCanonical12(value float64) (float64, error) {
	if math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > 1e12 {
		return 0, fmt.Errorf("non-finite or out-of-range value")
	}
	if value == 0 {
		return 0, nil
	}
	encoded := strconv.FormatFloat(value, 'g', 12, 64)
	canonical, err := strconv.ParseFloat(encoded, 64)
	if err != nil || math.IsNaN(canonical) || math.IsInf(canonical, 0) {
		return 0, fmt.Errorf("cannot canonicalize value")
	}
	if canonical == 0 {
		canonical = 0
	}
	return canonical, nil
}

func ffNeumaier(values []float64) float64 {
	sum, correction := 0.0, 0.0
	for _, value := range values {
		next := sum + value
		if math.Abs(sum) >= math.Abs(value) {
			correction += (sum - next) + value
		} else {
			correction += (value - next) + sum
		}
		sum = next
	}
	return sum + correction
}

func ffActivation(kind ComputationalActivation, value float64) (float64, error) {
	switch kind {
	case ActivationIdentity:
		return value, nil
	case ActivationReLU:
		return math.Max(0, value), nil
	case ActivationSigmoid:
		if value >= 0 {
			return 1 / (1 + math.Exp(-value)), nil
		}
		exp := math.Exp(value)
		return exp / (1 + exp), nil
	case ActivationTanh:
		return math.Tanh(value), nil
	default:
		return 0, fmt.Errorf("unsupported activation %q", kind)
	}
}

func ffDigest(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

type ffEdgeRange struct {
	start int
	end   int
}

func evaluateFeedForwardConformance(model FeedForwardModelV2, inputs map[string]float64) (ffConformanceResult, error) {
	modelDigest, err := feedForwardModelV2Digest(model)
	if err != nil {
		return ffConformanceResult{}, err
	}
	if model.ContentDigest != modelDigest {
		return ffConformanceResult{}, fmt.Errorf("feed-forward model digest mismatch")
	}
	plan, err := ValidateFeedForwardModelV2(model)
	if err != nil {
		return ffConformanceResult{}, err
	}
	inputIDs := make([]string, 0)
	nodes := make(map[string]ComputationalNode, len(model.Nodes))
	for _, node := range model.Nodes {
		nodes[node.ID] = node
		if node.Role == ComputationalInput {
			inputIDs = append(inputIDs, node.ID)
		}
	}
	sort.Strings(inputIDs)
	if len(inputs) != len(inputIDs) {
		return ffConformanceResult{}, fmt.Errorf("input set does not exactly match model")
	}
	values := make(map[string]float64, len(nodes))
	canonicalInputs := make([]ffConformanceInput, 0, len(inputIDs))
	for _, id := range inputIDs {
		raw, ok := inputs[id]
		if !ok || math.IsNaN(raw) || math.IsInf(raw, 0) || math.Abs(raw) > 1e6 {
			return ffConformanceResult{}, fmt.Errorf("missing or invalid input %q", id)
		}
		canonical, err := ffCanonical12(raw)
		if err != nil {
			return ffConformanceResult{}, err
		}
		values[id] = canonical
		canonicalInputs = append(canonicalInputs, ffConformanceInput{NodeID: id, Value: canonical})
	}
	inputDigest, err := ffDigest(canonicalInputs)
	if err != nil {
		return ffConformanceResult{}, err
	}

	// Sort one edge copy and index contiguous incoming ranges. This avoids a
	// per-node edge slice, a per-node term slice, and repeated sort closures.
	edges := append([]ComputationalSynapse(nil), model.Synapses...)
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].To != edges[j].To {
			return edges[i].To < edges[j].To
		}
		if edges[i].From != edges[j].From {
			return edges[i].From < edges[j].From
		}
		return edges[i].ID < edges[j].ID
	})
	incoming := make(map[string]ffEdgeRange, len(nodes))
	for start := 0; start < len(edges); {
		end := start + 1
		for end < len(edges) && edges[end].To == edges[start].To {
			end++
		}
		incoming[edges[start].To] = ffEdgeRange{start: start, end: end}
		start = end
	}

	for _, id := range plan.NodeOrder {
		node := nodes[id]
		if node.Role == ComputationalInput {
			continue
		}
		rangeForNode := incoming[id]
		sum, correction := 0.0, 0.0
		for _, edge := range edges[rangeForNode.start:rangeForNode.end] {
			source, ok := values[edge.From]
			if !ok {
				return ffConformanceResult{}, fmt.Errorf("source %q has not been evaluated", edge.From)
			}
			term := source * edge.Weight
			next := sum + term
			if math.Abs(sum) >= math.Abs(term) {
				correction += (sum - next) + term
			} else {
				correction += (term - next) + sum
			}
			sum = next
		}
		weighted := sum + correction
		if math.IsNaN(weighted) || math.IsInf(weighted, 0) || math.Abs(weighted) > 1e12 {
			return ffConformanceResult{}, fmt.Errorf("weighted sum outside numeric domain at %q", id)
		}
		activated, err := ffActivation(node.Activation, weighted)
		if err != nil {
			return ffConformanceResult{}, err
		}
		canonical, err := ffCanonical12(activated)
		if err != nil {
			return ffConformanceResult{}, fmt.Errorf("node %q: %w", id, err)
		}
		values[id] = canonical
	}
	outputs := make([]ffConformanceValue, 0)
	for _, node := range model.Nodes {
		if node.Role == ComputationalOutput {
			outputs = append(outputs, ffConformanceValue{NodeID: node.ID, Value: values[node.ID]})
		}
	}
	sort.Slice(outputs, func(i, j int) bool { return outputs[i].NodeID < outputs[j].NodeID })
	result := ffConformanceResult{
		ModelDigest: model.ContentDigest,
		Profile:     FeedForwardProfile,
		Algorithm:   FeedForwardNumericAlgorithm,
		InputDigest: inputDigest,
		Outputs:     outputs,
	}
	result.Digest, err = ffDigest(result)
	return result, err
}

func ffFixtureForConformance(t testing.TB) FeedForwardModelV2 {
	t.Helper()
	model, err := SealFeedForwardModelV2(FeedForwardModelV2{
		SchemaVersion: FeedForwardModelSchemaVersion,
		Profile:       FeedForwardProfile,
		ID:            "ff-conformance-golden",
		Revision:      1,
		Nodes: []ComputationalNode{
			{ID: "input-a", Role: ComputationalInput, Activation: ActivationIdentity},
			{ID: "input-b", Role: ComputationalInput, Activation: ActivationIdentity},
			{ID: "hidden", Role: ComputationalHidden, Activation: ActivationSigmoid},
			{ID: "output", Role: ComputationalOutput, Activation: ActivationTanh},
		},
		Synapses: []ComputationalSynapse{
			{ID: "a-hidden", From: "input-a", To: "hidden", Weight: 0.4},
			{ID: "b-hidden", From: "input-b", To: "hidden", Weight: 0.3},
			{ID: "hidden-output", From: "hidden", To: "output", Weight: 0.8},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return model
}

func TestFeedForwardConformanceGoldenVector(t *testing.T) {
	model := ffFixtureForConformance(t)
	result, err := evaluateFeedForwardConformance(model, map[string]float64{
		"input-a": 1.25,
		"input-b": -0.75,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Outputs) != 1 || result.Outputs[0].NodeID != "output" {
		t.Fatalf("unexpected outputs: %+v", result.Outputs)
	}
	if got, want := strconv.FormatFloat(result.Outputs[0].Value, 'g', 12, 64), "0.425718701264"; got != want {
		t.Fatalf("golden output changed: got %s want %s", got, want)
	}
	if result.Algorithm != "ieee754-f64-canonical-12-v1" || result.Digest == "" {
		t.Fatalf("incomplete result metadata: %+v", result)
	}
	if want := "a7eb3186d674021e9a0931e49a725414b5d5f26d9fb2c1fd17b96bd8e3491cf8"; result.Digest != want {
		t.Fatalf("cross-architecture golden digest changed: got %s want %s", result.Digest, want)
	}
}

func TestFeedForwardConformanceActivationsAndCanonicalization(t *testing.T) {
	cases := []struct {
		activation ComputationalActivation
		input      float64
		want       string
	}{
		{ActivationIdentity, math.Copysign(0, -1), "0"},
		{ActivationReLU, -7, "0"},
		{ActivationReLU, 7, "7"},
		{ActivationSigmoid, 0, "0.5"},
		{ActivationSigmoid, 1000, "1"},
		{ActivationSigmoid, -1000, "0"},
		{ActivationTanh, 0, "0"},
		{ActivationTanh, 1, "0.761594155956"},
	}
	for _, tc := range cases {
		got, err := ffActivation(tc.activation, tc.input)
		if err != nil {
			t.Fatal(err)
		}
		canonical, err := ffCanonical12(got)
		if err != nil {
			t.Fatal(err)
		}
		if encoded := strconv.FormatFloat(canonical, 'g', 12, 64); encoded != tc.want {
			t.Errorf("%s(%g): got %s want %s", tc.activation, tc.input, encoded, tc.want)
		}
	}
}

func TestFeedForwardConformanceNeumaierAndInputValidation(t *testing.T) {
	if got := ffNeumaier([]float64{1e16, 1, -1e16}); got != 1 {
		t.Fatalf("compensated sum lost low-magnitude term: %g", got)
	}
	model := ffFixtureForConformance(t)
	for name, inputs := range map[string]map[string]float64{
		"missing":      {"input-a": 1},
		"unknown":      {"input-a": 1, "input-b": 2, "extra": 3},
		"nan":          {"input-a": math.NaN(), "input-b": 0},
		"infinity":     {"input-a": math.Inf(1), "input-b": 0},
		"out-of-range": {"input-a": 1e6 + 1, "input-b": 0},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := evaluateFeedForwardConformance(model, inputs); err == nil {
				t.Fatal("invalid input set was accepted")
			}
		})
	}
}

func TestFeedForwardConformanceOrderDoesNotChangeDigest(t *testing.T) {
	model := ffFixtureForConformance(t)
	inputs := map[string]float64{"input-a": 1.25, "input-b": -0.75}
	first, err := evaluateFeedForwardConformance(model, inputs)
	if err != nil {
		t.Fatal(err)
	}
	model.Nodes[0], model.Nodes[len(model.Nodes)-1] = model.Nodes[len(model.Nodes)-1], model.Nodes[0]
	model.Synapses[0], model.Synapses[len(model.Synapses)-1] = model.Synapses[len(model.Synapses)-1], model.Synapses[0]
	second, err := evaluateFeedForwardConformance(model, inputs)
	if err != nil {
		t.Fatal(err)
	}
	if first.Digest != second.Digest {
		t.Fatalf("array permutation changed result digest: %s != %s", first.Digest, second.Digest)
	}
}

func ffBenchmarkModel(b *testing.B, nodeCount int) (FeedForwardModelV2, map[string]float64) {
	b.Helper()
	hiddenCount := nodeCount - 2
	layerCount := (hiddenCount + 15) / 16
	if layerCount > MaxFeedForwardDepth-2 {
		layerCount = MaxFeedForwardDepth - 2
	}
	layers := make([][]string, 0, layerCount)
	nodes := make([]ComputationalNode, 0, nodeCount)
	inputID := "node-00000"
	nodes = append(nodes, ComputationalNode{ID: inputID, Role: ComputationalInput, Activation: ActivationIdentity})
	nextID := 1
	remaining := hiddenCount
	for layer := 0; layer < layerCount; layer++ {
		width := 16
		if layer == layerCount-1 {
			width = remaining
		}
		ids := make([]string, 0, width)
		for j := 0; j < width; j++ {
			id := fmt.Sprintf("node-%05d", nextID)
			nextID++
			ids = append(ids, id)
			nodes = append(nodes, ComputationalNode{ID: id, Role: ComputationalHidden, Activation: ActivationIdentity})
		}
		layers = append(layers, ids)
		remaining -= width
	}
	outputID := fmt.Sprintf("node-%05d", nextID)
	nodes = append(nodes, ComputationalNode{ID: outputID, Role: ComputationalOutput, Activation: ActivationIdentity})
	targetEdges := 28
	if nodeCount >= 512 {
		targetEdges = 8192
	}
	if nodeCount == MaxFeedForwardNodes {
		targetEdges = MaxFeedForwardSynapses
	}
	edges := make([]ComputationalSynapse, 0, targetEdges)
	add := func(from, to string) {
		id := fmt.Sprintf("edge-%06d", len(edges))
		edges = append(edges, ComputationalSynapse{ID: id, From: from, To: to, Weight: 0.001})
	}
	previous := []string{inputID}
	for _, layer := range layers {
		for _, from := range previous {
			for _, to := range layer {
				add(from, to)
			}
		}
		previous = layer
	}
	for _, from := range previous {
		add(from, outputID)
	}
	// Fill remaining legal shortcut edges without increasing the longest path.
	for layerIndex := 0; len(edges) < targetEdges && layerIndex+2 < len(layers); layerIndex++ {
		for _, from := range layers[layerIndex] {
			for targetLayer := layerIndex + 2; targetLayer < len(layers) && len(edges) < targetEdges; targetLayer++ {
				for _, to := range layers[targetLayer] {
					if len(edges) == targetEdges {
						break
					}
					add(from, to)
				}
			}
		}
	}
	model, err := SealFeedForwardModelV2(FeedForwardModelV2{
		SchemaVersion: FeedForwardModelSchemaVersion,
		Profile:       FeedForwardProfile,
		ID:            fmt.Sprintf("ff-benchmark-%d", nodeCount),
		Revision:      1,
		Nodes:         nodes,
		Synapses:      edges,
	})
	if err != nil {
		b.Fatal(err)
	}
	return model, map[string]float64{inputID: 0.75}
}

func BenchmarkFeedForwardConformanceSmall(b *testing.B) {
	model, inputs := ffBenchmarkModel(b, 16)
	if len(model.Synapses) != 28 {
		b.Fatalf("small benchmark graph has %d synapses, want 28", len(model.Synapses))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := evaluateFeedForwardConformance(model, inputs); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkFeedForwardConformanceMedium(b *testing.B) {
	model, inputs := ffBenchmarkModel(b, 512)
	if len(model.Synapses) != 8192 {
		b.Fatalf("medium benchmark graph has %d synapses, want 8192", len(model.Synapses))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := evaluateFeedForwardConformance(model, inputs); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkFeedForwardConformanceMaximum(b *testing.B) {
	model, inputs := ffBenchmarkModel(b, MaxFeedForwardNodes)
	if len(model.Synapses) != MaxFeedForwardSynapses {
		b.Fatalf("maximum benchmark graph has %d synapses, want %d", len(model.Synapses), MaxFeedForwardSynapses)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := evaluateFeedForwardConformance(model, inputs); err != nil {
			b.Fatal(err)
		}
	}
}

func TestFeedForwardConformanceInputBoundariesAndDigestBinding(t *testing.T) {
	model := ffFixtureForConformance(t)
	for _, value := range []float64{-1e6, 1e6} {
		if _, err := evaluateFeedForwardConformance(model, map[string]float64{
			"input-a": value,
			"input-b": 0,
		}); err != nil {
			t.Fatalf("inclusive input boundary %g was rejected: %v", value, err)
		}
	}
	for _, value := range []float64{-1e6 - 1, 1e6 + 1} {
		if _, err := evaluateFeedForwardConformance(model, map[string]float64{
			"input-a": value,
			"input-b": 0,
		}); err == nil {
			t.Fatalf("out-of-domain input %g was accepted", value)
		}
	}

	baseInputs := map[string]float64{"input-a": 1.25, "input-b": -0.75}
	base, err := evaluateFeedForwardConformance(model, baseInputs)
	if err != nil {
		t.Fatal(err)
	}
	changedInput, err := evaluateFeedForwardConformance(model, map[string]float64{
		"input-a": 1.5, "input-b": -0.75,
	})
	if err != nil {
		t.Fatal(err)
	}
	if base.InputDigest == changedInput.InputDigest || base.Digest == changedInput.Digest {
		t.Fatal("changing an input did not change the input and result digests")
	}

	changedModelInput := model
	changedModelInput.Synapses = append([]ComputationalSynapse(nil), model.Synapses...)
	changedModelInput.Synapses[0].Weight = 0.41
	changedModel, err := SealFeedForwardModelV2(changedModelInput)
	if err != nil {
		t.Fatal(err)
	}
	changedModelResult, err := evaluateFeedForwardConformance(changedModel, baseInputs)
	if err != nil {
		t.Fatal(err)
	}
	if base.ModelDigest == changedModelResult.ModelDigest || base.Digest == changedModelResult.Digest {
		t.Fatal("changing the model did not change the model and result digests")
	}
}

func TestFeedForwardConformanceCompensatedAccumulationInEvaluator(t *testing.T) {
	model, err := SealFeedForwardModelV2(FeedForwardModelV2{
		SchemaVersion: FeedForwardModelSchemaVersion,
		Profile:       FeedForwardProfile,
		ID:            "ff-compensated-sum",
		Revision:      1,
		Nodes: []ComputationalNode{
			{ID: "a-large", Role: ComputationalInput, Activation: ActivationIdentity},
			{ID: "b-small", Role: ComputationalInput, Activation: ActivationIdentity},
			{ID: "c-negative", Role: ComputationalInput, Activation: ActivationIdentity},
			{ID: "result", Role: ComputationalOutput, Activation: ActivationIdentity},
		},
		Synapses: []ComputationalSynapse{
			{ID: "large", From: "a-large", To: "result", Weight: 1},
			{ID: "small", From: "b-small", To: "result", Weight: 1},
			{ID: "negative", From: "c-negative", To: "result", Weight: 1},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := evaluateFeedForwardConformance(model, map[string]float64{
		"a-large":    1e6,
		"b-small":    1e-6,
		"c-negative": -1e6,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strconv.FormatFloat(result.Outputs[0].Value, 'g', 12, 64), "1e-06"; got != want {
		t.Fatalf("compensated evaluator sum: got %s want %s", got, want)
	}
}

func TestFeedForwardConformanceBranchingAndMultipleOutputs(t *testing.T) {
	model, err := SealFeedForwardModelV2(FeedForwardModelV2{
		SchemaVersion: FeedForwardModelSchemaVersion,
		Profile:       FeedForwardProfile,
		ID:            "ff-branching-multi-output",
		Revision:      1,
		Nodes: []ComputationalNode{
			{ID: "input-a", Role: ComputationalInput, Activation: ActivationIdentity},
			{ID: "input-b", Role: ComputationalInput, Activation: ActivationIdentity},
			{ID: "hidden-a", Role: ComputationalHidden, Activation: ActivationSigmoid},
			{ID: "hidden-b", Role: ComputationalHidden, Activation: ActivationReLU},
			{ID: "output-a", Role: ComputationalOutput, Activation: ActivationTanh},
			{ID: "output-b", Role: ComputationalOutput, Activation: ActivationIdentity},
		},
		Synapses: []ComputationalSynapse{
			{ID: "a-ha", From: "input-a", To: "hidden-a", Weight: 0.5},
			{ID: "b-ha", From: "input-b", To: "hidden-a", Weight: 0.25},
			{ID: "a-hb", From: "input-a", To: "hidden-b", Weight: 0.75},
			{ID: "b-hb", From: "input-b", To: "hidden-b", Weight: 0.5},
			{ID: "ha-oa", From: "hidden-a", To: "output-a", Weight: 1},
			{ID: "hb-ob", From: "hidden-b", To: "output-b", Weight: 1},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	inputs := map[string]float64{"input-a": 2, "input-b": 4}
	first, err := evaluateFeedForwardConformance(model, inputs)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Outputs) != 2 || first.Outputs[0].NodeID != "output-a" || first.Outputs[1].NodeID != "output-b" {
		t.Fatalf("outputs are not complete and canonically ordered: %+v", first.Outputs)
	}

	permuted := model
	permuted.Nodes = append([]ComputationalNode(nil), model.Nodes...)
	permuted.Synapses = append([]ComputationalSynapse(nil), model.Synapses...)
	permuted.Nodes[0], permuted.Nodes[len(permuted.Nodes)-1] = permuted.Nodes[len(permuted.Nodes)-1], permuted.Nodes[0]
	permuted.Synapses[0], permuted.Synapses[len(permuted.Synapses)-1] = permuted.Synapses[len(permuted.Synapses)-1], permuted.Synapses[0]
	second, err := evaluateFeedForwardConformance(permuted, inputs)
	if err != nil {
		t.Fatal(err)
	}
	if first.Digest != second.Digest {
		t.Fatalf("branching graph digest changed after array permutation: %s != %s", first.Digest, second.Digest)
	}
}
