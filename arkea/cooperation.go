package arkea

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// ContributionStatus separates receipt, evaluation and possible integration.
// Accepted means validated as a proposal; it never means incorporated.
type ContributionStatus string

const (
	ContributionReceived      ContributionStatus = "received"
	ContributionAccepted      ContributionStatus = "accepted"
	ContributionRejected      ContributionStatus = "rejected"
	ContributionIndeterminate ContributionStatus = "indeterminate"
	ContributionSuperseded    ContributionStatus = "superseded"
)

// ExternalOrigin is a declared identity, not authenticated model identity.
type ExternalOrigin struct {
	Provider    string `json:"provider"`
	Model       string `json:"model"`
	Session     string `json:"session,omitempty"`
	Attestation string `json:"attestation,omitempty"`
}

// ContributionInput is an external proposal scoped to a PER identity/version.
// Claims and evidence references are separate: a model assertion is not evidence.
type ContributionInput struct {
	Origin        ExternalOrigin  `json:"origin"`
	ParentRootCID per.RootCID     `json:"parent_root_cid"`
	ParentVersion uint64          `json:"parent_version"`
	Claims        []ReasoningFact `json:"claims"`
	EvidenceCIDs  []string        `json:"evidence_cids"`
	ExpiresAt     time.Time       `json:"expires_at,omitempty"`
}

// Contribution is immutable input plus an explicit evaluation state.
type Contribution struct {
	ID            string             `json:"id"`
	Origin        ExternalOrigin     `json:"origin"`
	ParentRootCID       per.RootCID      `json:"parent_root_cid"`
	ParentVersion       uint64           `json:"parent_version"`
	Claims              []ReasoningFact  `json:"claims"`
	EvidenceCIDs        []string         `json:"evidence_cids"`
	ExpiresAt     time.Time          `json:"expires_at,omitempty"`
	Status        ContributionStatus `json:"status"`
	Validation    *ValidationReport  `json:"validation,omitempty"`
	ReceivedAt    time.Time          `json:"received_at"`
}

// IntegrationProposal is a reviewable handoff to PER. It is not a transition.
type IntegrationProposal struct {
	ProposalID          string           `json:"proposal_id"`
	ContributionID      string           `json:"contribution_id"`
	ParentRootCID per.RootCID        `json:"parent_root_cid"`
	ParentVersion uint64             `json:"parent_version"`
	Claims        []ReasoningFact    `json:"claims"`
	EvidenceCIDs  []string           `json:"evidence_cids"`
	Validation          ValidationReport `json:"validation"`
	RequiresPERApproval bool             `json:"requires_per_approval"`
}

// CooperativeProtocol is a bounded in-memory protocol ledger. Durable history
// and committed knowledge remain responsibilities of PER and are not implied.
type CooperativeProtocol struct {
	mu    sync.RWMutex
	max   int
	items map[string]Contribution
}

func NewCooperativeProtocol(maxContributions int) (*CooperativeProtocol, error) {
	if maxContributions < 1 || maxContributions > 100000 {
		return nil, fmt.Errorf("arkea: contribution capacity must be between 1 and 100000")
	}
	return &CooperativeProtocol{max: maxContributions, items: make(map[string]Contribution)}, nil
}

// SubmitContribution is idempotent by content fingerprint. It does not trust
// the declared model name or treat claims as independently verified evidence.
func (p *CooperativeProtocol) SubmitContribution(input ContributionInput, now time.Time) (Contribution, error) {
	if p == nil || now.IsZero() || strings.TrimSpace(input.Origin.Provider) == "" ||
		strings.TrimSpace(input.Origin.Model) == "" || input.ParentRootCID == "" ||
		len(input.Claims) == 0 {
		return Contribution{}, fmt.Errorf("arkea: contribution requires origin, parent identity and at least one claim")
	}
	if !input.ExpiresAt.IsZero() && !input.ExpiresAt.After(now) {
		return Contribution{}, fmt.Errorf("arkea: contribution expiry must be in the future")
	}
	for i, claim := range input.Claims {
		if err := validateFact(claim); err != nil {
			return Contribution{}, fmt.Errorf("arkea: contribution claim %d: %w", i, err)
		}
	}
	evidence := append([]string(nil), input.EvidenceCIDs...)
	for _, cid := range evidence {
		if strings.TrimSpace(cid) == "" {
			return Contribution{}, fmt.Errorf("arkea: empty evidence reference")
		}
	}
	sort.Strings(evidence)
	for i := 1; i < len(evidence); i++ {
		if evidence[i] == evidence[i-1] {
			return Contribution{}, fmt.Errorf("arkea: duplicate evidence reference")
		}
	}
	claims := cloneFacts(input.Claims)
	sort.Slice(claims, func(i, j int) bool { return factKey(claims[i]) < factKey(claims[j]) })
	canonical := input
	canonical.Claims = claims
	canonical.EvidenceCIDs = evidence
	payload, err := json.Marshal(canonical)
	if err != nil {
		return Contribution{}, err
	}
	sum := sha256.Sum256(payload)
	id := "arkea-contribution:sha256:" + hex.EncodeToString(sum[:])

	p.mu.Lock()
	defer p.mu.Unlock()
	if existing, ok := p.items[id]; ok {
		return cloneContribution(existing), nil
	}
	if len(p.items) >= p.max {
		return Contribution{}, fmt.Errorf("arkea: contribution ledger capacity reached")
	}
	item := Contribution{
		ID: id, Origin: input.Origin, ParentRootCID: input.ParentRootCID,
		ParentVersion: input.ParentVersion, Claims: cloneFacts(claims),
		EvidenceCIDs: evidence, ExpiresAt: input.ExpiresAt,
		Status: ContributionReceived, ReceivedAt: now,
	}
	p.items[id] = item
	return cloneContribution(item), nil
}

// EvaluateContribution evaluates all three dimensions against the current
// parent version. Stale or expired proposals cannot be accepted.
func (p *CooperativeProtocol) EvaluateContribution(id string, currentParentVersion uint64, assessments []DimensionAssessment, now time.Time) (Contribution, error) {
	if p == nil || strings.TrimSpace(id) == "" || now.IsZero() {
		return Contribution{}, fmt.Errorf("arkea: contribution ID and evaluation time are required")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	item, ok := p.items[id]
	if !ok {
		return Contribution{}, fmt.Errorf("arkea: contribution not found")
	}
	if item.Status != ContributionReceived {
		return cloneContribution(item), fmt.Errorf("arkea: contribution is not awaiting evaluation")
	}
	if (!item.ExpiresAt.IsZero() && !item.ExpiresAt.After(now)) || item.ParentVersion != currentParentVersion {
		item.Status = ContributionSuperseded
		p.items[id] = item
		return cloneContribution(item), nil
	}
	report, err := UnifyValidation(assessments)
	if err != nil {
		return Contribution{}, err
	}
	if err := requireAssessmentEvidence(report.Assessments); err != nil {
		return Contribution{}, fmt.Errorf("arkea: contribution evaluation: %w", err)
	}
	item.Validation = &report
	switch report.Value {
	case per.ZyrionTrue:
		item.Status = ContributionAccepted
	case per.ZyrionFalse:
		item.Status = ContributionRejected
	case per.ZyrionIndeterminate:
		item.Status = ContributionIndeterminate
	default:
		return Contribution{}, fmt.Errorf("arkea: invalid unified validation result")
	}
	p.items[id] = item
	return cloneContribution(item), nil
}

func (p *CooperativeProtocol) GetContribution(id string) (Contribution, bool) {
	if p == nil {
		return Contribution{}, false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	item, ok := p.items[id]
	return cloneContribution(item), ok
}

// ProposeIntegration creates a reviewable PER handoff. No entity is changed.
func (p *CooperativeProtocol) ProposeIntegration(id string) (IntegrationProposal, error) {
	item, ok := p.GetContribution(id)
	if !ok {
		return IntegrationProposal{}, fmt.Errorf("arkea: contribution not found")
	}
	if item.Status != ContributionAccepted || item.Validation == nil {
		return IntegrationProposal{}, fmt.Errorf("arkea: only an accepted contribution can produce an integration proposal")
	}
	payload, err := json.Marshal(struct {
		ID         string
		Validation ValidationReport
	}{item.ID, *item.Validation})
	if err != nil {
		return IntegrationProposal{}, err
	}
	sum := sha256.Sum256(payload)
	return IntegrationProposal{
		ProposalID:     "arkea-integration:sha256:" + hex.EncodeToString(sum[:]),
		ContributionID: item.ID, ParentRootCID: item.ParentRootCID,
		ParentVersion: item.ParentVersion, Claims: cloneFacts(item.Claims),
		EvidenceCIDs: append([]string(nil), item.EvidenceCIDs...),
		Validation:   *item.Validation, RequiresPERApproval: true,
	}, nil
}

func cloneContribution(item Contribution) Contribution {
	item.Claims = cloneFacts(item.Claims)
	item.EvidenceCIDs = append([]string(nil), item.EvidenceCIDs...)
	if item.Validation != nil {
		report := *item.Validation
		report.Assessments = append([]DimensionAssessment(nil), report.Assessments...)
		for i := range report.Assessments {
			report.Assessments[i].EvidenceCIDs = append([]string(nil), report.Assessments[i].EvidenceCIDs...)
		}
		report.EvidenceCIDs = append([]string(nil), report.EvidenceCIDs...)
		item.Validation = &report
	}
	return item
}
