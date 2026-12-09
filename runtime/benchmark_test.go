package per

import (
	"context"
	"fmt"
	"testing"
	"time"
)

const benchmarkLispSource = "(progn (+ 10 20 30 40) (str \"per\" \"-benchmark\") (equal 42 (+ 20 22)))"

type benchmarkAuthenticator struct{}

func (benchmarkAuthenticator) Authenticate(context.Context, string) error {
	return nil
}

type benchmarkPersister struct{}

func (benchmarkPersister) PersistWithOutbox(context.Context, Record, OutboxMessage) error {
	return nil
}

type benchmarkOutboxStore struct{}

func (benchmarkOutboxStore) Claim(context.Context, string, int, time.Duration) ([]OutboxMessage, error) {
	return nil, nil
}

func (benchmarkOutboxStore) Ack(context.Context, string, string) error {
	return nil
}

func (benchmarkOutboxStore) Retry(context.Context, string, string, time.Time, string) error {
	return nil
}

type benchmarkOperation struct {
	key   string
	value string
}

func (op benchmarkOperation) Apply(state *MutableState) error {
	state.Set(op.key, op.value)
	return nil
}

func newBenchmarkEntity() (*Entity, error) {
	return NewEntity(Config{
		Identity: Identity{
			RootCID: "benchmark-root",
			NodeID:  "benchmark-node",
			PeerID:  "benchmark-peer",
		},
		Authority:     NewAuthority("benchmark-owner", nil),
		Initial:       map[string]string{"counter": "0"},
		Authenticator: benchmarkAuthenticator{},
		Persister:     benchmarkPersister{},
		Outbox:        benchmarkOutboxStore{},
	})
}

// BenchmarkLispAIParse measures parsing only; the source string is fixed.
func BenchmarkLispAIParse(b *testing.B) {
	options := DefaultLispParseOptions()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := ParseLispValue(benchmarkLispSource, options); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkLispAIEvaluate measures symbolic evaluation without parsing or persistence.
func BenchmarkLispAIEvaluate(b *testing.B) {
	form, err := ParseLispValue(benchmarkLispSource, DefaultLispParseOptions())
	if err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	env := NewLispEnvironment(nil)
	options := DefaultLispEvalOptions()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := EvaluateLisp(ctx, form, env, options); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkZyrionRule measures a two-condition rule over an immutable snapshot.
func BenchmarkZyrionRule(b *testing.B) {
	entity, err := newBenchmarkEntity()
	if err != nil {
		b.Fatal(err)
	}
	snapshot := entity.Snapshot()
	rule := ZyrionRule{
		ID: "benchmark-rule",
		Conditions: []ZyrionCondition{
			{Path: "counter", Operator: "eq", Expected: "0"},
			{Path: "counter", Operator: "exists"},
		},
		ThenValue: "1",
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := EvaluateZyrionRule(rule, "counter", snapshot); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkTransitionInMemoryPersister measures the transition engine with a no-op
// persistence adapter. It intentionally excludes disk durability, outbox delivery,
// network transfer, and IPFS block encoding.
func BenchmarkTransitionInMemoryPersister(b *testing.B) {
	entity, err := newBenchmarkEntity()
	if err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i > 0 && i%128 == 0 {
			entity, err = newBenchmarkEntity()
			if err != nil {
				b.Fatal(err)
			}
		}
		request := TransitionRequest{
			ID:              fmt.Sprintf("benchmark-transition-%d", i+1),
			ActorID:         "benchmark-owner",
			Capability:      "benchmark:write",
			ExpectedVersion: uint64(i % 128),
			Operation:       benchmarkOperation{key: "counter", value: fmt.Sprint(i + 1)},
		}
		if _, err := entity.RequestTransition(ctx, request); err != nil {
			b.Fatal(err)
		}
	}
}
