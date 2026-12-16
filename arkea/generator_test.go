package arkea

import (
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func generatorAssessments(internal, relational, external per.ZyrionValue) []DimensionAssessment {
	items := assessments(internal, relational, external)
	for i := range items {
		items[i].EvidenceCIDs = []string{"evidence-" + string(items[i].Dimension)}
	}
	return items
}

func generatorRequest(t *testing.T) (CandidateRequest, *per.Entity) {
	t.Helper()
	entity := testEntity(t)
	snapshot := entity.Snapshot()
	source, err := NewAbstraction(entity, AbstractionSpec{
		Label: "underlying mechanisms",
		Capabilities: []Capability{
			{ID: "recognize-relations", Description: "recognizes typed relations", Contract: "returns normalized relation descriptors"},
			{ID: "evaluate-conditions", Description: "evaluates declared conditions", Contract: "returns ternary condition assessments"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return CandidateRequest{
		ParentRootCID: entity.Identity().RootCID,
		ParentVersion: snapshot.Version,
		Need: IntellectualNeed{
			ID: "need-new-capability", Problem: "the current abstraction cannot evaluate a relation under stated conditions",
			RequiredOutcome:      "produce a validated conditional relation assessment",
			RequiredCapabilityID: "conditional-relation-assessment",
			Context:              "bounded research experiment", EvidenceCIDs: []string{"evidence-observed-gap"},
		},
		SourceAbstractions: []Abstraction{source},
		Sources: []CapabilitySource{
			{RootCID: source.RootCID, EntityVersion: source.EntityVersion, CapabilityID: "recognize-relations"},
			{RootCID: source.RootCID, EntityVersion: source.EntityVersion, CapabilityID: "evaluate-conditions"},
		},
		ProposedCapability: Capability{
			ID:          "conditional-relation-assessment",
			Description: "conditional relation assessor",
			Contract:    "combines relation recognition with ternary condition evaluation; emits a scoped assessment",
		},
		Relations:            []Relation{{ID: "r1", Predicate: "composes", Target: "recognize-relations"}},
		Constraints:          []Constraint{{ID: "c1", Statement: "does not grant authority or commit a PER transition"}},
		NeedAssessments:      generatorAssessments(per.ZyrionTrue, per.ZyrionFalse, per.ZyrionTrue),
		CandidateAssessments: generatorAssessments(per.ZyrionTrue, per.ZyrionTrue, per.ZyrionTrue),
	}, entity
}

func TestGenerateCandidateComposesCapabilitiesWithoutCreatingPERIdentity(t *testing.T) {
	request, entity := generatorRequest(t)
	request.NeedAssessments[1].Failure = FailureStructuralInsufficiency
	before := entity.Snapshot().Version

	candidate, err := GenerateCandidate(request)
	if err != nil {
		t.Fatal(err)
	}
	if !candidate.Eligible || candidate.Validation.Decision != DecisionAccept {
		t.Fatalf("fully validated candidate was not eligible: %+v", candidate)
	}
	if candidate.CandidateID == "" || candidate.ParentRootCID != entity.Identity().RootCID ||
		candidate.ParentVersion != before || len(candidate.Sources) != 2 {
		t.Fatalf("candidate lost scope or source provenance: %+v", candidate)
	}
	if len(candidate.Descriptor.Capabilities) != 1 ||
		candidate.Descriptor.Capabilities[0].ID != request.Need.RequiredCapabilityID {
		t.Fatalf("candidate did not expose the requested composed capability: %+v", candidate.Descriptor)
	}
	if entity.Snapshot().Version != before || candidate.CandidateID == string(entity.Identity().RootCID) {
		t.Fatal("candidate generation mutated PER or claimed a PER RootCID")
	}
}

func TestGenerateCandidatePreservesIndeterminateValidationButDoesNotApprove(t *testing.T) {
	request, _ := generatorRequest(t)
	request.NeedAssessments[1].Failure = FailureStructuralInsufficiency
	request.CandidateAssessments = generatorAssessments(per.ZyrionTrue, per.ZyrionIndeterminate, per.ZyrionTrue)

	candidate, err := GenerateCandidate(request)
	if err != nil {
		t.Fatal(err)
	}
	if candidate.Eligible || candidate.Validation.Value != per.ZyrionIndeterminate ||
		candidate.Validation.Decision != DecisionGatherEvidence {
		t.Fatalf("indeterminate candidate was incorrectly approved or erased: %+v", candidate.Validation)
	}
}

func TestGenerateCandidateRequiresStructuralInsufficiency(t *testing.T) {
	request, _ := generatorRequest(t)
	request.NeedAssessments = generatorAssessments(per.ZyrionTrue, per.ZyrionTrue, per.ZyrionTrue)
	if _, err := GenerateCandidate(request); err == nil {
		t.Fatal("generator accepted a request without a validated structural gap")
	}
}

func TestGenerateCandidateRequiresDistinctDeclaredSources(t *testing.T) {
	request, _ := generatorRequest(t)
	request.NeedAssessments[1].Failure = FailureStructuralInsufficiency
	request.Sources = request.Sources[:1]
	if _, err := GenerateCandidate(request); err == nil {
		t.Fatal("generator accepted fewer than two underlying capabilities")
	}

	request, _ = generatorRequest(t)
	request.NeedAssessments[1].Failure = FailureStructuralInsufficiency
	request.Sources[1].CapabilityID = "missing-capability"
	if _, err := GenerateCandidate(request); err == nil {
		t.Fatal("generator accepted a capability absent from its source abstraction")
	}
}

func TestGenerateCandidateRequiresEvidenceForEveryValidationDimension(t *testing.T) {
	request, _ := generatorRequest(t)
	request.NeedAssessments[1].Failure = FailureStructuralInsufficiency
	request.CandidateAssessments[2].EvidenceCIDs = nil
	if _, err := GenerateCandidate(request); err == nil {
		t.Fatal("generator accepted an external assessment without evidence")
	}
}

func TestGenerateCandidateFingerprintIsDeterministic(t *testing.T) {
	request, _ := generatorRequest(t)
	request.NeedAssessments[1].Failure = FailureStructuralInsufficiency
	first, err := GenerateCandidate(request)
	if err != nil {
		t.Fatal(err)
	}
	request.Sources[0], request.Sources[1] = request.Sources[1], request.Sources[0]
	second, err := GenerateCandidate(request)
	if err != nil {
		t.Fatal(err)
	}
	if first.CandidateID != second.CandidateID {
		t.Fatalf("same candidate produced different fingerprints: %q != %q", first.CandidateID, second.CandidateID)
	}
}
