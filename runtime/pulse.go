// ES: Pulse es una señal asíncrona dirigida a una identidad concreta. El hub
// local conserva un registro acotado y distribuye por organismo sin reemplazar
// persistencia, autoridad ni sincronización del DAG.
// EN: Pulse is an asynchronous signal addressed to a specific identity. The local
// hub keeps a bounded log and dispatches by organism without replacing persistence,
// authority, or DAG synchronization.
package per

import (
	"crypto/sha256"
	"fmt"
	"sync"
	"time"
)

const (
	defaultPulseLogSize = 256
	maxPulseFields      = 64
	maxPulseBytes       = 16 << 10
)

// Pulse is the identity-directed communication unit inherited from PrismaTec-Core.
// Data and Meta are bounded string maps so transport adapters can encode them safely.
type Pulse struct {
	ID        string            `json:"id,omitempty"`
	Target    string            `json:"target"`
	Type      string            `json:"type"`
	Data      map[string]string `json:"data,omitempty"`
	Meta      map[string]string `json:"meta,omitempty"`
	Source    string            `json:"source,omitempty"`
	Timestamp time.Time         `json:"timestamp"`
	Sequence  uint64            `json:"sequence"`
}

// PulseHandler receives a defensive copy of a pulse.
type PulseHandler func(Pulse)

// PulseHub provides local all-target and identity-targeted delivery plus a bounded log.
// Handlers run outside the hub lock; handlers should return promptly.
type PulseHub struct {
	mu       sync.RWMutex
	handlers []PulseHandler
	byTarget map[string][]PulseHandler
	log      []Pulse
	logMax   int
	seq      uint64
	seen     map[string]struct{}
	events   chan Pulse
	closed   bool
}

// NewPulseHub creates a hub with a bounded log and event stream (default 256).
func NewPulseHub(logMax int) *PulseHub {
	if logMax <= 0 {
		logMax = defaultPulseLogSize
	}
	return &PulseHub{
		byTarget: make(map[string][]PulseHandler),
		logMax:   logMax,
		seen:     make(map[string]struct{}),
		events:   make(chan Pulse, logMax),
	}
}

// Subscribe registers a handler for every pulse.
func (h *PulseHub) Subscribe(handler PulseHandler) {
	if h == nil || handler == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.handlers = append(h.handlers, handler)
}

// SubscribeTarget registers a handler only for the exact target identity.
func (h *PulseHub) SubscribeTarget(target string, handler PulseHandler) {
	if h == nil || target == "" || handler == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.byTarget[target] = append(h.byTarget[target], handler)
}

// Emit validates, sequences, records, and dispatches one pulse. A non-empty ID
// deduplicates retries while the pulse remains in the bounded recent log.
func (h *PulseHub) Emit(pulse Pulse) error {
	if h == nil || pulse.Target == "" || len(pulse.Target) > 512 ||
		pulse.Type == "" || len(pulse.Type) > 128 || len(pulse.Source) > 256 ||
		len(pulse.ID) > 128 || len(pulse.Data)+len(pulse.Meta) > maxPulseFields {
		return ErrInvalidConfig
	}
	// Preflight caller-owned maps before copying them so an oversized pulse
	// cannot force an unbounded allocation inside the hub.
	totalBytes := len(pulse.Target) + len(pulse.Type) + len(pulse.Source) + len(pulse.ID)
	for key, value := range pulse.Data {
		if key == "" {
			return ErrInvalidConfig
		}
		totalBytes += len(key) + len(value)
	}
	for key, value := range pulse.Meta {
		if key == "" {
			return ErrInvalidConfig
		}
		totalBytes += len(key) + len(value)
	}
	if totalBytes > maxPulseBytes {
		return fmt.Errorf("%w: pulse payload exceeds %d bytes", ErrInvalidConfig, maxPulseBytes)
	}
	pulse.Data = clonePulseFields(pulse.Data)
	pulse.Meta = clonePulseFields(pulse.Meta)
	if pulse.Timestamp.IsZero() {
		pulse.Timestamp = time.Now().UTC()
	} else {
		pulse.Timestamp = pulse.Timestamp.UTC()
	}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return ErrInvalidConfig
	}
	if pulse.ID != "" {
		if _, exists := h.seen[pulse.ID]; exists {
			h.mu.Unlock()
			return nil
		}
	}
	h.seq++
	pulse.Sequence = h.seq
	h.log = append(h.log, clonePulse(pulse))
	if len(h.log) > h.logMax {
		evicted := h.log[0]
		h.log = append([]Pulse(nil), h.log[len(h.log)-h.logMax:]...)
		if evicted.ID != "" {
			delete(h.seen, evicted.ID)
		}
	}
	if pulse.ID != "" {
		h.seen[pulse.ID] = struct{}{}
	}
	all := append([]PulseHandler(nil), h.handlers...)
	targeted := append([]PulseHandler(nil), h.byTarget[pulse.Target]...)

	// The stream is advisory and bounded. Drop its oldest queued item rather
	// than blocking a committed transition on a slow local consumer.
	select {
	case h.events <- clonePulse(pulse):
	default:
		select {
		case <-h.events:
		default:
		}
		select {
		case h.events <- clonePulse(pulse):
		default:
		}
	}
	h.mu.Unlock()

	for _, handler := range all {
		handler(clonePulse(pulse))
	}
	for _, handler := range targeted {
		handler(clonePulse(pulse))
	}
	return nil
}

// Events returns the bounded advisory stream. Slow consumers may miss old pulses;
// the durable entity DAG remains the source of truth.
func (h *PulseHub) Events() <-chan Pulse {
	if h == nil {
		return nil
	}
	return h.events
}

// Recent returns a defensive copy of the newest n pulses (newest last).
// n <= 0 returns the complete retained log.
func (h *PulseHub) Recent(n int) []Pulse {
	if h == nil {
		return nil
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	start := 0
	if n > 0 && n < len(h.log) {
		start = len(h.log) - n
	}
	out := make([]Pulse, len(h.log)-start)
	for i, pulse := range h.log[start:] {
		out[i] = clonePulse(pulse)
	}
	return out
}

// Count returns the number of pulses currently retained.
func (h *PulseHub) Count() int {
	if h == nil {
		return 0
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.log)
}

// Seq returns the last assigned monotonic local sequence.
func (h *PulseHub) Seq() uint64 {
	if h == nil {
		return 0
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.seq
}

func clonePulseFields(fields map[string]string) map[string]string {
	if fields == nil {
		return nil
	}
	copied := make(map[string]string, len(fields))
	for key, value := range fields {
		copied[key] = value
	}
	return copied
}

func clonePulse(pulse Pulse) Pulse {
	pulse.Data = clonePulseFields(pulse.Data)
	pulse.Meta = clonePulseFields(pulse.Meta)
	return pulse
}

// pulseFromEntityHead adapts a validated entity-head event to the original
// identity-directed Pulse contract. The deterministic ID makes outbox retries
// and peer relays idempotent within the bounded recent log.
func pulseFromEntityHead(event EntityEvent, source string) Pulse {
	id := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf(
		"%s\x00%d\x00%s\x00%s",
		event.RootCID, event.Version, event.HeadCommitCID, event.EvidenceHash,
	))))
	return Pulse{
		ID: id, Target: string(event.RootCID), Type: "entity.head.committed",
		Data: map[string]string{
			"version":       fmt.Sprintf("%d", event.Version),
			"commit_cid":    event.HeadCommitCID,
			"evidence_hash": event.EvidenceHash,
		},
		Meta: map[string]string{"schema_version": fmt.Sprintf("%d", event.SchemaVersion)},
		Source: source, Timestamp: event.IssuedAt,
	}
}


// Pulses exposes the local bounded stream of identity-directed lifecycle signals.
// The stream is advisory; Recent and EntitySync remain the reconciliation sources.
func (b *EntityEventBus) Pulses() <-chan Pulse {
	if b == nil || b.pulses == nil {
		return nil
	}
	return b.pulses.Events()
}

// PulseHub exposes local target subscriptions and bounded history.
func (b *EntityEventBus) PulseHub() *PulseHub {
	if b == nil {
		return nil
	}
	return b.pulses
}


// Close closes the advisory event stream. The owning EntityEventBus calls this
// after its network consumer and replay workers have stopped.
func (h *PulseHub) Close() {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.closed {
		h.closed = true
		close(h.events)
	}
}
