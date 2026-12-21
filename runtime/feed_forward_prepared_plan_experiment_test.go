package per

import (
	"fmt"
	"math"
	"sort"
	"testing"
)

// ffPreparedConformanceModel is an experiment-only owned snapshot. Its slices
// and indexes are constructed from a private copy and are never exposed.
type ffPreparedConformanceModel struct {
	modelDigest  string
	nodes        []ComputationalNode
	nodeIndex    map[string]int
	order        []int
	edges        []ffPreparedEdge
	incoming     []ffEdgeRange
	inputIDs     []string
	inputIndexes []int
	outputIndexes []int
}

type ffPreparedEdge struct {
	from   int
	weight float64
}

func prepareFeedForwardConformanceModel(model FeedForwardModelV2) (ffPreparedConformanceModel, error) {
	owned := model
	owned.Nodes = append([]ComputationalNode(nil), model.Nodes...)
	owned.Synapses = append([]ComputationalSynapse(nil), model.Synapses...)
	owned.EvidenceCIDs = append([]string(nil), model.EvidenceCIDs...)

	digest, err := feedForwardModelV2Digest(owned)
	if err != nil {
		return ffPreparedConformanceModel{}, err
	}
	if owned.ContentDigest != digest {
		return ffPreparedConformanceModel{}, fmt.Errorf("feed-forward model digest mismatch")
	}
	plan, err := ValidateFeedForwardModelV2(owned)
	if err != nil {
		return ffPreparedConformanceModel{}, err
	}

	prepared := ffPreparedConformanceModel{
		modelDigest: owned.ContentDigest,
		nodes: owned.Nodes,
		nodeIndex: make(map[string]int, len(owned.Nodes)),
		order: make([]int, 0, len(plan.NodeOrder)),
		incoming: make([]ffEdgeRange, len(owned.Nodes)),
	}
	for i, node := range prepared.nodes {
		prepared.nodeIndex[node.ID] = i
		if node.Role == ComputationalInput {
			prepared.inputIDs = append(prepared.inputIDs, node.ID)
			prepared.inputIndexes = append(prepared.inputIndexes, i)
		}
		if node.Role == ComputationalOutput {
			prepared.outputIndexes = append(prepared.outputIndexes, i)
		}
	}
	sort.Strings(prepared.inputIDs)
	sort.Slice(prepared.inputIndexes, func(i, j int) bool {
		return prepared.nodes[prepared.inputIndexes[i]].ID < prepared.nodes[prepared.inputIndexes[j]].ID
	})
	sort.Slice(prepared.outputIndexes, func(i, j int) bool {
		return prepared.nodes[prepared.outputIndexes[i]].ID < prepared.nodes[prepared.outputIndexes[j]].ID
	})
	for _, id := range plan.NodeOrder {
		prepared.order = append(prepared.order, prepared.nodeIndex[id])
	}

	edges := append([]ComputationalSynapse(nil), owned.Synapses...)
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].To != edges[j].To {
			return edges[i].To < edges[j].To
		}
		if edges[i].From != edges[j].From {
			return edges[i].From < edges[j].From
		}
		return edges[i].ID < edges[j].ID
	})
	prepared.edges = make([]ffPreparedEdge, len(edges))
	for i, edge := range edges {
		prepared.edges[i] = ffPreparedEdge{
			from: prepared.nodeIndex[edge.From],
			weight: edge.Weight,
		}
	}
	for start := 0; start < len(edges); {
		end := start + 1
		for end < len(edges) && edges[end].To == edges[start].To {
			end++
		}
		target := prepared.nodeIndex[edges[start].To]
		prepared.incoming[target] = ffEdgeRange{start: start, end: end}
		start = end
	}
	return prepared, nil
}

func evaluatePreparedFeedForwardConformance(model ffPreparedConformanceModel, inputs map[string]float64) (ffConformanceResult, error) {
	if len(inputs) != len(model.inputIDs) {
		return ffConformanceResult{}, fmt.Errorf("input set does not exactly match model")
	}
	values := make([]float64, len(model.nodes))
	canonicalInputs := make([]ffConformanceInput, 0, len(model.inputIDs))
	for i, id := range model.inputIDs {
		raw, ok := inputs[id]
		if !ok || math.IsNaN(raw) || math.IsInf(raw, 0) || math.Abs(raw) > 1e6 {
			return ffConformanceResult{}, fmt.Errorf("missing or invalid input %q", id)
		}
		canonical, err := ffCanonical12(raw)
		if err != nil {
			return ffConformanceResult{}, err
		}
		values[model.inputIndexes[i]] = canonical
		canonicalInputs = append(canonicalInputs, ffConformanceInput{NodeID: id, Value: canonical})
	}
	inputDigest, err := ffDigest(canonicalInputs)
	if err != nil {
		return ffConformanceResult{}, err
	}

	for _, nodeIndex := range model.order {
		node := model.nodes[nodeIndex]
		if node.Role == ComputationalInput {
			continue
		}
		r := model.incoming[nodeIndex]
		sum, correction := 0.0, 0.0
		for _, edge := range model.edges[r.start:r.end] {
			term := values[edge.from] * edge.weight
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
			return ffConformanceResult{}, fmt.Errorf("weighted sum outside numeric domain at %q", node.ID)
		}
		activated, err := ffActivation(node.Activation, weighted)
		if err != nil {
			return ffConformanceResult{}, err
		}
		canonical, err := ffCanonical12(activated)
		if err != nil {
			return ffConformanceResult{}, fmt.Errorf("node %q: %w", node.ID, err)
		}
		values[nodeIndex] = canonical
	}

	outputs := make([]ffConformanceValue, 0, len(model.outputIndexes))
	for _, index := range model.outputIndexes {
		outputs = append(outputs, ffConformanceValue{
			NodeID: model.nodes[index].ID,
			Value: values[index],
		})
	}
	result := ffConformanceResult{
		ModelDigest: model.modelDigest,
		Profile: FeedForwardProfile,
		Algorithm: FeedForwardNumericAlgorithm,
		InputDigest: inputDigest,
		Outputs: outputs,
	}
	result.Digest, err = ffDigest(result)
	return result, err
}

func TestFeedForwardPreparedPlanMatchesReference(t *testing.T) {
	model := ffFixtureForConformance(t)
	inputs := map[string]float64{"input-a": 1.25, "input-b": -0.75}
	prepared, err := prepareFeedForwardConformanceModel(model)
	if err != nil {
		t.Fatal(err)
	}
	want, err := evaluateFeedForwardConformance(model, inputs)
	if err != nil {
		t.Fatal(err)
	}
	got, err := evaluatePreparedFeedForwardConformance(prepared, inputs)
	if err != nil {
		t.Fatal(err)
	}
	if got.Digest != want.Digest {
		t.Fatalf("prepared result digest %s differs from reference %s", got.Digest, want.Digest)
	}
}

func TestFeedForwardPreparedPlanOwnsModelSnapshot(t *testing.T) {
	model := ffFixtureForConformance(t)
	inputs := map[string]float64{"input-a": 1.25, "input-b": -0.75}
	prepared, err := prepareFeedForwardConformanceModel(model)
	if err != nil {
		t.Fatal(err)
	}
	before, err := evaluatePreparedFeedForwardConformance(prepared, inputs)
	if err != nil {
		t.Fatal(err)
	}
	model.Nodes[0].ID = "mutated-input"
	model.Synapses[0].Weight = 0.99
	model.EvidenceCIDs = append(model.EvidenceCIDs, "mutated-evidence")
	after, err := evaluatePreparedFeedForwardConformance(prepared, inputs)
	if err != nil {
		t.Fatal(err)
	}
	if before.Digest != after.Digest {
		t.Fatalf("prepared snapshot changed after caller model mutation: %s != %s", before.Digest, after.Digest)
	}
}

func TestFeedForwardPreparedPlanRejectsInvalidInputs(t *testing.T) {
	model := ffFixtureForConformance(t)
	prepared, err := prepareFeedForwardConformanceModel(model)
	if err != nil {
		t.Fatal(err)
	}
	for name, inputs := range map[string]map[string]float64{
		"missing": {"input-a": 1},
		"unknown": {"input-a": 1, "input-b": 2, "extra": 3},
		"nan": {"input-a": math.NaN(), "input-b": 0},
		"infinity": {"input-a": math.Inf(1), "input-b": 0},
		"out-of-range": {"input-a": 1e6 + 1, "input-b": 0},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := evaluatePreparedFeedForwardConformance(prepared, inputs); err == nil {
				t.Fatal("invalid input set was accepted")
			}
		})
	}
}

func benchmarkPreparedFeedForward(b *testing.B, nodeCount int) {
	model, inputs := ffBenchmarkModel(b, nodeCount)
	prepared, err := prepareFeedForwardConformanceModel(model)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := evaluatePreparedFeedForwardConformance(prepared, inputs); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkFeedForwardPreparedSmall(b *testing.B) {
	benchmarkPreparedFeedForward(b, 16)
}

func BenchmarkFeedForwardPreparedMedium(b *testing.B) {
	benchmarkPreparedFeedForward(b, 512)
}

func BenchmarkFeedForwardPreparedMaximum(b *testing.B) {
	benchmarkPreparedFeedForward(b, MaxFeedForwardNodes)
}

func benchmarkPrepareFeedForward(b *testing.B, nodeCount int) {
	model, _ := ffBenchmarkModel(b, nodeCount)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := prepareFeedForwardConformanceModel(model); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkFeedForwardPrepareSmall(b *testing.B) {
	benchmarkPrepareFeedForward(b, 16)
}

func BenchmarkFeedForwardPrepareMedium(b *testing.B) {
	benchmarkPrepareFeedForward(b, 512)
}

func BenchmarkFeedForwardPrepareMaximum(b *testing.B) {
	benchmarkPrepareFeedForward(b, MaxFeedForwardNodes)
}
