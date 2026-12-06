// Package inventory tests entity-owned stock rules and the mandatory PER transition path.
//
// ES: Las pruebas cubren reglas del dominio, rechazos de autoridad y fallos en fronteras
// externas. Los adaptadores son dobles locales; estos tests no afirman persistencia durable.
// EN: Tests cover domain rules, authority rejection, and external-boundary failures. The
// adapters are local fakes; these tests do not claim durable persistence.
package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

type testAuthenticator struct{ err error }

func (auth testAuthenticator) Authenticate(context.Context, string) error { return auth.err }

type testPersister struct {
	err     error
	records []per.Record
}

func (store *testPersister) Persist(_ context.Context, record per.Record) error {
	store.records = append(store.records, record)
	return store.err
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
}

func newFixture(t *testing.T, initial int64, grants map[string][]string) fixture {
	t.Helper()
	store, replica := &testPersister{}, &testReplicator{}
	entity, err := New(Config{
		Identity:      per.Identity{RootCID: "root:inventory:sku-1", NodeID:"node:warehouse-a", PeerID:"peer:test"},
		Authority:     per.NewAuthority("owner", grants),
		ProductID:     "sku-1",
		WarehouseID:   "warehouse-a",
		Initial:       initial,
		Authenticator: testAuthenticator{},
		Persister:     store,
		Replicator:    replica,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return fixture{entity: entity, store: store, replica: replica}
}

func TestInventoryNewRejectsMissingIdentityAndNegativeInitialStock(t *testing.T) {
	// ES: La entidad no nace sin referencias de dominio ni con una invariante ya rota.
	// EN: The entity cannot start without domain references or with an already-broken invariant.
	base := Config{
		Identity:      per.Identity{RootCID: "root:inventory"},
		ProductID:     "sku",
		WarehouseID:   "warehouse",
		Authenticator: testAuthenticator{},
		Persister:     &testPersister{},
		Replicator:    &testReplicator{},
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
	if len(fixture.store.records) != 4 || len(fixture.replica.records) != 4 {
		t.Fatalf("adapter records = persisted %d, replicated %d; want 4 including genesis", len(fixture.store.records), len(fixture.replica.records))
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
	if _, err := fixture.entity.Receive(context.Background(), "negative-version", "clerk", -1, 1); err == nil {
		t.Fatal("Receive() accepted a negative expected version")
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
		if _, err := fixture.entity.Receive(context.Background(), "replicate-fail", "clerk", 0, 1); err == nil {
			t.Fatal("Receive() succeeded despite replication failure")
		}
		if got := fixture.entity.Read(); got.Quantity != 4 || got.Version != 0 {
			t.Fatalf("replication failure changed inventory: %+v", got)
		}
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


func TestInventorySchemaAndTypedContentFollowGovernedTransitions(t *testing.T) {
	// ES: El esquema y el estado tipado se confirman mediante RequestTransition.
	// Cada recepción actualiza el record del manifiesto y la validación del runtime
	// comprueba el contrato antes de persistir la nueva versión.
	// EN: The schema and typed state are committed through RequestTransition. Each receipt
	// updates the manifest record and runtime validation checks the contract before persistence.
	ctx := context.Background()
	contentStore, err := per.OpenFileContentStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	persister, replicator := &testPersister{}, &testReplicator{}
	entity, err := New(Config{
		Identity: per.Identity{RootCID: "root:inventory:schema", NodeID: "node:warehouse-a", PeerID: "peer:test"},
		Authority: per.NewAuthority("owner", map[string][]string{
			"owner": {"inventory.schema.initialize"},
			"clerk": {WriteCapability},
		}),
		ProductID: "sku-schema", WarehouseID: "warehouse-a", Initial: 7,
		Authenticator: testAuthenticator{}, Persister: persister, Replicator: replicator,
		ContentStore: contentStore,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.InitializeSchema(ctx, "schema-init", "visitor"); !errors.Is(err, per.ErrUnauthorized) {
		t.Fatalf("unauthorized schema initialization error = %v", err)
	}
	if got := entity.Read(); got.Version != 0 || got.Quantity != 7 {
		t.Fatalf("unauthorized initialization changed entity: %+v", got)
	}
	if _, err := entity.InitializeSchema(ctx, "schema-init-authorized", "owner"); err != nil {
		t.Fatalf("InitializeSchema() error = %v", err)
	}
	if _, err := entity.Receive(ctx, "receive-after-schema", "clerk", 1, 6); err != nil {
		t.Fatalf("Receive() after schema initialization error = %v", err)
	}
	snapshot := entity.runtime.Snapshot()
	manifestBytes, err := contentStore.Get(ctx, per.ContentCID(snapshot.ContentManifestCID))
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := per.DecodeContentManifest(manifestBytes)
	if err != nil {
		t.Fatal(err)
	}
	var stateEntry *per.ContentEntry
	for i := range manifest.Entries {
		if manifest.Entries[i].Path == schemaStatePath {
			stateEntry = &manifest.Entries[i]
			break
		}
	}
	if stateEntry == nil {
		t.Fatal("typed inventory state is missing from the content manifest")
	}
	recordBytes, err := contentStore.Get(ctx, stateEntry.CID)
	if err != nil {
		t.Fatal(err)
	}
	var record struct {
		Type string `json:"$type"`
		Fields struct {
			ProductID string `json:"product_id"`
			WarehouseID string `json:"warehouse_id"`
			Quantity int64 `json:"quantity"`
		} `json:"fields"`
	}
	if err := json.Unmarshal(recordBytes, &record); err != nil {
		t.Fatal(err)
	}
	if record.Type != schemaID || record.Fields.ProductID != "sku-schema" ||
		record.Fields.WarehouseID != "warehouse-a" || record.Fields.Quantity != 13 {
		t.Fatalf("typed inventory record = %+v, want product sku-schema, warehouse warehouse-a, quantity 13", record)
	}
	if manifest.EntityVersion != snapshot.Version || snapshot.Version != 2 {
		t.Fatalf("manifest/entity versions = %d/%d, want 2/2", manifest.EntityVersion, snapshot.Version)
	}
}
