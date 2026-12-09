package per

import (
	"context"
	"testing"
)

func TestEvaluateAOSManifestMindUsesNativeZyrionAndCoreIdentity(t *testing.T) {
	manifest, err := CompileLISPAIAOS(`
(flow warehouse
  (version "1.0.0")
  (orge stock-control
    (rule positive-stock
      (when (gt stock 3))
      (then availability "available")
      (indeterminate "review"))
  ))
`, RootCID("root:aos-mind"))
	if err != nil {
		t.Fatal(err)
	}
	belief := mindTestBelief(t, manifest.RootCID, CoreEpistemicAffirmed, "inventory source confirms entity")
	result, err := EvaluateAOSManifestMind(
		context.Background(),
		Snapshot{Version: 5, values: map[string]string{"stock": "8"}},
		manifest,
		[]CoreBelief{belief},
		MindOptions{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.RootCID != manifest.RootCID || result.Value != ZyrionTrue ||
		len(result.Actions) != 1 || result.Actions[0].RuleID != "alset:org:stock-control:1/positive-stock" ||
		result.Actions[0].TargetPath != "availability" || result.Actions[0].Value != "available" {
		t.Fatalf("AOS rule did not reach native Mind/Zyrion proposal: %+v", result)
	}
}

func TestEvaluateAOSManifestMindRejectsForeignCoreBelief(t *testing.T) {
	manifest, err := CompileLISPAIAOS("(flow x (orge worker))", RootCID("root:aos"))
	if err != nil {
		t.Fatal(err)
	}
	foreign := mindTestBelief(t, "root:other", CoreEpistemicAffirmed, "foreign evidence")
	if _, err := EvaluateAOSManifestMind(context.Background(), Snapshot{}, manifest, []CoreBelief{foreign}, MindOptions{}); err == nil {
		t.Fatal("AOS manifest accepted a Core belief from another organism")
	}
}
