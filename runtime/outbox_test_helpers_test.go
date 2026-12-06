package per

import (
	"context"
	"sort"
	"sync"
	"time"
)

type testOutboxEntry struct {
	message OutboxMessage
	owner string
	leaseUntil time.Time
	nextAttempt time.Time
	acked bool
}

type testOutbox struct {
	mu sync.Mutex
	entries map[string]*testOutboxEntry
}

func newTestOutbox() *testOutbox {
	return &testOutbox{entries: make(map[string]*testOutboxEntry)}
}

func (s *testOutbox) enqueue(message OutboxMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.entries[message.ID]; !exists {
		s.entries[message.ID] = &testOutboxEntry{message: message}
	}
}

func (s *testOutbox) Claim(ctx context.Context, worker string, limit int, lease time.Duration) ([]OutboxMessage, error) {
	if err := ctx.Err(); err != nil { return nil, err }
	if worker == "" || limit <= 0 || lease <= 0 { return nil, ErrInvalidOutboxClaim }
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	result := make([]OutboxMessage, 0, limit)
	for _, entry := range s.entries {
		if entry.acked || now.Before(entry.nextAttempt) || (entry.owner != "" && now.Before(entry.leaseUntil)) { continue }
		entry.owner, entry.leaseUntil = worker, now.Add(lease)
		result = append(result, entry.message)
		if len(result) == limit { break }
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].RootCID != result[j].RootCID { return result[i].RootCID < result[j].RootCID }
		return result[i].Sequence < result[j].Sequence
	})
	return result, nil
}

func (s *testOutbox) Ack(ctx context.Context, id, worker string) error {
	if err := ctx.Err(); err != nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := s.entries[id]
	if entry == nil || entry.acked || entry.owner != worker || time.Now().After(entry.leaseUntil) { return ErrOutboxLeaseLost }
	entry.acked, entry.owner = true, ""
	return nil
}

func (s *testOutbox) Retry(ctx context.Context, id, worker string, next time.Time, message string) error {
	if err := ctx.Err(); err != nil { return err }
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := s.entries[id]
	if entry == nil || entry.acked || entry.owner != worker || time.Now().After(entry.leaseUntil) { return ErrOutboxLeaseLost }
	entry.message.LastError = message
	entry.message.Attempts++
	entry.nextAttempt, entry.owner = next, ""
	return nil
}

func (s *testOutbox) pending() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, entry := range s.entries { if !entry.acked { count++ } }
	return count
}

type failingReplicator struct { err error }
func (r failingReplicator) Replicate(context.Context, Record) error { return r.err }

