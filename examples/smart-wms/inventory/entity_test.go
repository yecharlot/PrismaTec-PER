// Package inventory tests entity-owned stock rules and the mandatory PER transition path.
//
// ES: Las pruebas cubren reglas del dominio, rechazos de autoridad y fallos en fronteras
// externas. Los adaptadores son dobles locales; estos tests no afirman persistencia durable.
// EN: Tests cover domain rules, authority rejection, and external-boundary failures. The
// adapters are local fakes; these tests do not claim durable persistence.
package inventory

import (
	"context"
	"errors"
	"testing"
	"time"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)


type testOutbox struct { messages []per.OutboxMessage; owners map[string]string; acked map[string]bool }
func (store *testOutbox) Claim(ctx context.Context, worker string, limit int, lease time.Duration) ([]per.OutboxMessage, error) {
	if err := ctx.Err(); err != nil { return nil, err }
	if store.owners == nil { store.owners = map[string]string{}; store.acked = map[string]bool{} }
	var claimed []per.OutboxMessage
	for _, message := range store.messages {
		if store.acked[message.ID] || store.owners[message.ID] != "" { continue }
		store.owners[message.ID] = worker
		claimed = append(claimed, message)
		if len(claimed) == limit { break }
	}
	return claimed, nil
}
func (store *testOutbox) Ack(ctx context.Context, id, worker string) error {
	if err := ctx.Err(); err != nil { return err }
	if store.owners[id] != worker { return per.ErrOutboxLeaseLost }
	store.acked[id] = true
	delete(store.owners, id)
	return nil
}
func (store *testOutbox) Retry(ctx context.Context, id, worker string, _ time.Time, _ string) error {
	if err := ctx.Err(); err != nil { return err }
	if store.owners[id] != worker { return per.ErrOutboxLeaseLost }
	delete(store.owners, id)
	return nil
}

type testAuthenticator struct{ err error }

func (auth testAuthenticator) Authenticate(context.Context, string) error { return auth.err }

type testPersister struct {
	err     error
	records []per.Record
	outbox *testOutbox
}

func (store *testPersister) PersistWithOutbox(_ context.Context, record per.Record, message per.OutboxMessage) error {
	if store.err != nil { return store.err }
	store.records = append(store.records, record)
	store.outbox.messages = append(store.outbox.messages, message)
	return nil
}

type testReplicator struct {
	err     error
	records []per.Record
}

func (replica *testReplicator) Replicate(_ context.Context, record per.Record) error {
	replica.records = append(replica.records, record)
	return replica.err
}

type fixture struct {
	entity *InventoryEntity
	store  *testPersister
	replica *testReplicator
	outbox *testOutbox
}

func newFixture(t *testing.T, initial int64, grants map[string][]string) fixture {
	t.Helper()
	outbox := &testOutbox{}
	store, replica := &testPersister{outbox: outbox}, &testReplicator{}
	entity, err := New(Config{
		Identity:      per.Identity{RootCID: "root:inventory:sku-1"},
		Authority:     per.NewAuthority("owner", grants),
		ProductID:     "sku-1",
		WarehouseID:   "warehouse-a",
		Initial:       initial,
		Authenticator: testAuthenticator{},
		Persister:     store,
		Outbox:        outbox,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return fixture{entity: entity, store: store, replica: replica, outbox: outbox}
}

func TestInventoryNewRejectsMissingIdentityAndNegativeInitialStock(t *testing.T) {
	// ES: La entidad no nace sin referencias de dominio ni con una invariante ya rota.
	// EN: The entity cannot start without domain references or with an already-broken invariant.
	base := Config{
		Identity:      per.Identity{RootCID: "root:inventory"},
		ProductID:     "sku",
		WarehouseID:   "warehouse",
		Authenticator: testAuthenticator{},
		Persister:     &testPersister{outbox: &testOutbox{}},
		Outbox:        &testOutbox{},
	}
	for _, mutate := range []func(*Config){
		func(config *Config) { config.ProductID = "" },
		func(config *Config) { config.WarehouseID = "" },
		func(config *Config) { config.Initial = -1 },
	} {
		config := base
		mutate(&config)
		if _, err := New(config); err == nil {
			t.Fatal("New() accepted invalid inventory configuration")
		}
	}
}

func TestInventoryReceiveDispatchAndAdjustmentCommitWithEvidence(t *testing.T) {
	// ES: Cada operación aumenta una sola versión, persiste evidencia y conserva
	// identidad de producto y almacén mientras la cantidad cambia.
	// EN: Each operation advances one version, persists evidence, and preserves product
	// and warehouse identity while quantity changes.
	fixture := newFixture(t, 10, map[string][]string{"clerk": {WriteCapability}})
	first, err := fixture.entity.Receive(context.Background(), "receive-1", "clerk", 0, 5)
	if err != nil || first.ToVersion != 1 {
		t.Fatalf("Receive() = evidence %+v, error %v", first, err)
	}
	second, err := fixture.entity.Dispatch(context.Background(), "dispatch-1", "clerk", 1, 3)
	if err != nil || second.PreviousHash != first.Hash {
		t.Fatalf("Dispatch() = evidence %+v, error %v", second, err)
	}
	third, err := fixture.entity.Adjust(context.Background(), "adjust-1", "clerk", 2, -2)
	if err != nil || third.PreviousHash != second.Hash {
		t.Fatalf("Adjust() = evidence %+v, error %v", third, err)
	}
	state := fixture.entity.Read()
	if state.Quantity != 10 || state.Version != 3 || state.ProductID != "sku-1" || state.WarehouseID != "warehouse-a" {
		t.Fatalf("Read() = %+v, want quantity 10, version 3 and stable identity", state)
	}
	dispatcher, err := per.NewOutboxDispatcher(fixture.outbox, fixture.replica)
	if err != nil { t.Fatal(err) }
	delivered, err := dispatcher.DispatchBatch(context.Background(), "inventory-worker", 10, time.Minute)
	if err != nil || delivered != 3 { t.Fatalf("outbox dispatch = %d, %v; want 3", delivered, err) }
	if len(fixture.store.records) != 3 || len(fixture.replica.records) != 3 {
		t.Fatalf("adapter records = persisted %d, replicated %d; want 3 each", len(fixture.store.records), len(fixture.replica.records))
	}
}

func TestInventoryRejectsInvalidQuantityTransitionsWithoutCommit(t *testing.T) {
	// ES: Salidas excesivas y parámetros sin significado no pueden mutar stock ni historia.
	// EN: Excessive issues and meaningless quantities cannot mutate stock or history.
	fixture := newFixture(t, 4, map[string][]string{"clerk": {WriteCapability}})
	if _, err := fixture.entity.Dispatch(context.Background(), "too-much", "clerk", 0, 5); err == nil {
		t.Fatal("Dispatch() accepted stock below zero")
	}
	if _, err := fixture.entity.Receive(context.Background(), "zero-in", "clerk", 0, 0); err == nil {
		t.Fatal("Receive() accepted zero quantity")
	}
	if _, err := fixture.entity.Dispatch(context.Background(), "negative-out", "clerk", 0, -1); err == nil {
		t.Fatal("Dispatch() accepted negative quantity")
	}
	if _, err := fixture.entity.Adjust(context.Background(), "zero-adjust", "clerk", 0, 0); err == nil {
		t.Fatal("Adjust() accepted a zero adjustment")
	}
	if got := fixture.entity.Read(); got.Quantity != 4 || got.Version != 0 {
		t.Fatalf("rejected transitions changed inventory: %+v", got)
	}
	if len(fixture.entity.runtime.History()) != 0 {
		t.Fatal("rejected transitions created committed history")
	}
}

func TestInventoryAuthorityAndStaleVersionAreEnforcedByRuntime(t *testing.T) {
	// ES: La feature solicita una capacidad; el runtime autentica y autoriza al actor,
	// y rechaza propuestas basadas en una versión superada.
	// EN: The feature requests a capability; the runtime authenticates and authorizes the
	// actor and rejects proposals based on a superseded version.
	fixture := newFixture(t, 2, map[string][]string{"clerk": {WriteCapability}})
	if _, err := fixture.entity.Receive(context.Background(), "unauthorized", "visitor", 0, 1); !errors.Is(err, per.ErrUnauthorized) {
		t.Fatalf("unauthorized Receive() error = %v", err)
	}
	if _, err := fixture.entity.Receive(context.Background(), "authorized", "clerk", 0, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.entity.Receive(context.Background(), "stale", "clerk", 0, 1); !errors.Is(err, per.ErrStaleVersion) {
		t.Fatalf("stale Receive() error = %v", err)
	}
	if got := fixture.entity.Read(); got.Quantity != 3 || got.Version != 1 {
		t.Fatalf("rejected proposal changed inventory: %+v", got)
	}
}

func TestInventoryDoesNotCommitWhenExternalBoundaryFails(t *testing.T) {
	// ES: Un fallo de persistencia o réplica deja intacta la memoria confirmada.
	// EN: Persistence or replication failure leaves committed memory unchanged.
	t.Run("persistence", func(t *testing.T) {
		fixture := newFixture(t, 4, map[string][]string{"clerk": {WriteCapability}})
		fixture.store.err = errors.New("storage unavailable")
		if _, err := fixture.entity.Receive(context.Background(), "persist-fail", "clerk", 0, 1); err == nil {
			t.Fatal("Receive() succeeded despite persistence failure")
		}
		if got := fixture.entity.Read(); got.Quantity != 4 || got.Version != 0 {
			t.Fatalf("persistence failure changed inventory: %+v", got)
		}
	})
	t.Run("replication", func(t *testing.T) {
		fixture := newFixture(t, 4, map[string][]string{"clerk": {WriteCapability}})
		fixture.replica.err = errors.New("replica unavailable")
		if _, err := fixture.entity.Receive(context.Background(), "replicate-fail", "clerk", 0, 1); err != nil { t.Fatalf("Receive() error = %v", err) }
		dispatcher, err := per.NewOutboxDispatcher(fixture.outbox, fixture.replica)
		if err != nil { t.Fatal(err) }
		if delivered, err := dispatcher.DispatchBatch(context.Background(), "inventory-worker", 10, time.Minute); err == nil || delivered != 0 { t.Fatalf("DispatchBatch() = %d, %v; want failed delivery", delivered, err) }
		if got := fixture.entity.Read(); got.Quantity != 5 || got.Version != 1 { t.Fatalf("local commit lost after remote failure: %+v", got) }
	})
}

func TestInventoryRejectsArithmeticOverflow(t *testing.T) {
	// ES: Una cantidad representable no puede desbordarse silenciosamente al recibir stock.
	// EN: A representable quantity cannot silently overflow when stock is received.
	fixture := newFixture(t, int64(^uint64(0)>>1), map[string][]string{"clerk": {WriteCapability}})
	if _, err := fixture.entity.Receive(context.Background(), "overflow", "clerk", 0, 1); err == nil {
		t.Fatal("Receive() accepted overflowing quantity")
	}
	if got := fixture.entity.Read(); got.Quantity != int64(^uint64(0)>>1) || got.Version != 0 {
		t.Fatalf("overflow rejection changed inventory: %+v", got)
	}
}
