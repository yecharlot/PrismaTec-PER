package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/yecharlot/PrismaTec-PER/arkea"
)

const maxPersistedToolObservationBytes = 128 << 10

// PersistedToolObservation connects an interpreted MCP result to one open
// ARKEA inquiry. The source payload is retained by CID and the inquiry event
// commits that CID through PER. It does not assess truth or source authenticity.
type PersistedToolObservation struct {
	Event          arkea.ActiveInquiryEvent
	EvidenceCID    string
	Interpretation ToolInterpretation
}

type toolObservationEvidence struct {
	SchemaVersion  int
	Observation    ToolObservation
	Interpretation ToolInterpretation
	Language       string
}

// PersistToolObservation interprets one MCP result and commits it as an
// Indeterminate observation only when exactly one supported assertion matches
// the target of the named open inquiry. The full source result and interpretation
// are stored as a content-addressed evidence block before the PER transition.
func PersistToolObservation(
	ctx context.Context,
	memory *arkea.PERActiveInquiryMemory,
	questionID string,
	observation ToolObservation,
	language string,
	expectedVersion uint64,
	now time.Time,
) (PersistedToolObservation, error) {
	if ctx == nil || memory == nil || strings.TrimSpace(questionID) == "" || now.IsZero() {
		return PersistedToolObservation{}, fmt.Errorf("arkea MCP: context, inquiry memory, question ID and timestamp are required")
	}
	if strings.TrimSpace(observation.InvocationID) == "" ||
		strings.TrimSpace(observation.ServerID) == "" ||
		strings.TrimSpace(observation.ServerName) == "" ||
		strings.TrimSpace(observation.ToolName) == "" {
		return PersistedToolObservation{}, fmt.Errorf("arkea MCP: source provenance is incomplete")
	}
	records, err := memory.Records(ctx)
	if err != nil {
		return PersistedToolObservation{}, fmt.Errorf("arkea MCP: read active inquiries: %w", err)
	}
	var target *arkea.InquiryQuestion
	for i := range records {
		if records[i].Question.ID == questionID {
			if records[i].Status != arkea.ActiveInquiryPending {
				return PersistedToolObservation{}, fmt.Errorf("arkea MCP: target inquiry is not open")
			}
			question := records[i].Question
			target = &question
			break
		}
	}
	if target == nil {
		return PersistedToolObservation{}, fmt.Errorf("arkea MCP: target inquiry does not exist")
	}

	interpreted, err := InterpretToolObservation(observation, language)
	if err != nil {
		return PersistedToolObservation{}, err
	}
	facts, err := interpreted.Facts()
	if err != nil {
		return PersistedToolObservation{}, err
	}
	if len(facts) != 1 {
		return PersistedToolObservation{}, fmt.Errorf("arkea MCP: persistence requires exactly one supported semantic assertion; received %d", len(facts))
	}
	if facts[0].Statement != target.Target {
		return PersistedToolObservation{}, fmt.Errorf("arkea MCP: interpreted statement does not match the inquiry target")
	}

	evidence := toolObservationEvidence{
		SchemaVersion:  1,
		Observation:    observation,
		Interpretation: interpreted,
		Language:       language,
	}
	payload, err := json.Marshal(evidence)
	if err != nil {
		return PersistedToolObservation{}, fmt.Errorf("arkea MCP: encode source evidence: %w", err)
	}
	if len(payload) > maxPersistedToolObservationBytes {
		return PersistedToolObservation{}, fmt.Errorf("arkea MCP: complete source evidence exceeds %d bytes", maxPersistedToolObservationBytes)
	}
	identity := questionID + "\x00" + observation.ServerID + "\x00" +
		observation.InvocationID + "\x00" + observation.ToolName
	sum := sha256.Sum256([]byte(identity))
	observationID := "mcp-observation:" + hex.EncodeToString(sum[:])
	sourceID := "mcp-server:" + observation.ServerID

	event, cid, err := memory.ReceiveObservationWithEvidence(
		ctx, questionID, observationID, sourceID, facts[0], payload, expectedVersion, now,
	)
	if err != nil {
		return PersistedToolObservation{Interpretation: interpreted, EvidenceCID: cid}, err
	}
	return PersistedToolObservation{
		Event: event, EvidenceCID: cid, Interpretation: interpreted,
	}, nil
}
