package arkea

import (
	"testing"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

func contributionAssessments() []DimensionAssessment {
	return []DimensionAssessment{
		{Dimension: DimensionInternal, Value: per.ZyrionTrue, Context: "coherence", Rationale: "consistent", EvidenceCIDs: []string{"e:internal"}},
		{Dimension: DimensionRelational, Value: per.ZyrionTrue, Context: "relations", Rationale: "compatible", EvidenceCIDs: []string{"e:relational"}},
		{Dimension: DimensionExternal, Value: per.ZyrionTrue, Context: "observation", Rationale: "corroborated", EvidenceCIDs: []string{"e:external"}},
	}
}

func submitTestContribution(t *testing.T, protocol *CooperativeProtocol, now time.Time) Contribution {
	t.Helper()
	item, err := protocol.SubmitContribution(ContributionInput{
		Origin:        ExternalOrigin{Provider: "declared-provider", Model: "declared-model", Session: "session-1"},
		ParentRootCID: "root:cooperation", ParentVersion: 4,
		Claims: []ReasoningFact{{Statement: Statement{"entity", "has-property", "value"}, Value: per.ZyrionTrue}},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func TestContributionLifecycleSeparatesReceiptValidationAndIntegration(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	protocol, err := NewCooperativeProtocol(8)
	if err != nil {
		t.Fatal(err)
	}
	item := submitTestContribution(t, protocol, now)
	if item.Status != ContributionReceived {
		t.Fatalf("status=%s", item.Status)
	}
	evaluated, err := protocol.EvaluateContribution(item.ID, 4, contributionAssessments(), now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if evaluated.Status != ContributionAccepted {
		t.Fatalf("status=%s", evaluated.Status)
	}
	proposal, err := protocol.ProposeIntegration(item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !proposal.RequiresPERApproval || proposal.ParentVersion != 4 {
		t.Fatalf("unsafe integration proposal: %+v", proposal)
	}
	stored, ok := protocol.GetContribution(item.ID)
	if !ok || stored.Status != ContributionAccepted {
		t.Fatal("proposal incorrectly changed contribution status")
	}
}

func TestContributionSubmissionIsIdempotent(t *testing.T) {
	now := time.Now().UTC()
	protocol, _ := NewCooperativeProtocol(2)
	first := submitTestContribution(t, protocol, now)
	second := submitTestContribution(t, protocol, now)
	if first.ID != second.ID {
		t.Fatalf("duplicate contribution IDs differ: %s != %s", first.ID, second.ID)
	}
}

func TestContributionDoesNotTreatModelClaimAsEvidence(t *testing.T) {
	now := time.Now().UTC()
	protocol, _ := NewCooperativeProtocol(2)
	item := submitTestContribution(t, protocol, now)
	if len(item.EvidenceCIDs) != 0 || len(item.Claims) != 1 {
		t.Fatalf("claims and evidence were conflated: %+v", item)
	}
}

func TestContributionPreservesIndeterminateValidation(t *testing.T) {
	now := time.Now().UTC()
	protocol, _ := NewCooperativeProtocol(2)
	item := submitTestContribution(t, protocol, now)
	assessments := contributionAssessments()
	assessments[2].Value = per.ZyrionIndeterminate
	result, err := protocol.EvaluateContribution(item.ID, 4, assessments, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != ContributionIndeterminate {
		t.Fatalf("status=%s", result.Status)
	}
	if result.Validation.Value != per.ZyrionIndeterminate {
		t.Fatal("indeterminate was not preserved")
	}
	if _, err := protocol.ProposeIntegration(item.ID); err == nil {
		t.Fatal("indeterminate contribution produced an integration proposal")
	}
}

func TestContributionContradictionIsRejected(t *testing.T) {
	now := time.Now().UTC()
	protocol, _ := NewCooperativeProtocol(2)
	item := submitTestContribution(t, protocol, now)
	assessments := contributionAssessments()
	assessments[2].Value = per.ZyrionFalse
	assessments[2].Failure = FailureCorrectable
	result, err := protocol.EvaluateContribution(item.ID, 4, assessments, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != ContributionRejected {
		t.Fatalf("status=%s", result.Status)
	}
}

func TestStaleOrExpiredContributionCannotBeAccepted(t *testing.T) {
	now := time.Now().UTC()
	protocol, _ := NewCooperativeProtocol(2)
	item := submitTestContribution(t, protocol, now)
	result, err := protocol.EvaluateContribution(item.ID, 5, contributionAssessments(), now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != ContributionSuperseded {
		t.Fatalf("status=%s", result.Status)
	}
}

func TestContributionLedgerEnforcesCapacity(t *testing.T) {
	now := time.Now().UTC()
	protocol, _ := NewCooperativeProtocol(1)
	submitTestContribution(t, protocol, now)
	_, err := protocol.SubmitContribution(ContributionInput{
		Origin: ExternalOrigin{Provider: "p", Model: "m"}, ParentRootCID: "root:other",
		Claims: []ReasoningFact{{Statement: Statement{"s", "p", "o"}, Value: per.ZyrionTrue}},
	}, now)
	if err == nil {
		t.Fatal("ledger capacity was not enforced")
	}
}

func TestContributionCannotBeAcceptedWithoutEvidenceReferences(t *testing.T) {
	now := time.Now().UTC()
	protocol, _ := NewCooperativeProtocol(2)
	item := submitTestContribution(t, protocol, now)
	assessments := contributionAssessments()
	for i := range assessments {
		assessments[i].EvidenceCIDs = nil
	}
	if _, err := protocol.EvaluateContribution(item.ID, 4, assessments, now.Add(time.Second)); err == nil {
		t.Fatal("contribution evaluation without evidence references was accepted")
	}
	stored, ok := protocol.GetContribution(item.ID)
	if !ok || stored.Status != ContributionReceived {
		t.Fatal("failed evaluation changed the contribution state")
	}
}
