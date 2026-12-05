// Package per tests the public transition boundary and its failure semantics.
//
// ES: Estas pruebas especifican propiedades del runtime, no detalles internos de
// implementación: no hay commit parcial, la autoridad se verifica antes de ejecutar,
// snapshots no filtran escrituras y evidencia causal enlaza versiones confirmadas.
// Los adaptadores falsos son deterministas y deliberadamente locales; no pretenden
// probar durabilidad ni consenso distribuido.
//
// EN: These tests specify runtime properties rather than implementation details: there
// is no partial commit, authority is checked before execution, snapshots do not leak
// writes, and causal evidence links committed versions. Fake adapters are deterministic
// and intentionally local; they do not claim to test durability or distributed consensus.
package per

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
)

type testAuthenticator struct {
	mu    sync.Mutex
	err   error
	calls []string
}

func (a *testAuthenticator) Authenticate(_ context.Context, actor string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls = append(a.calls, actor)
	return a.err
}

func (a *testAuthenticator) callCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.calls)
}

type testPersister struct {
	mu      sync.Mutex
	err     error
	records []Record
}

func (p *testPersister) Persist(_ context.Context, record Record) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.records = append(p.records, record)
	return p.err
}

func (p *testPersister) snapshot() []Record {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Record(nil), p.records...)
}

type testReplicator struct {
	mu      sync.Mutex
	err     error
	records []Record
}

func (r *testReplicator) Replicate(_ context.Context, record Record) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, record)
	return r.err
}

func (r *testReplicator) snapshot() []Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Record(nil), r.records...)
}

type testOperation func(*MutableState) error

func (operation testOperation) Apply(state *MutableState) error { return operation(state) }

type testFixture struct {
	entity *Entity
	auth   *testAuthenticator
	store  *testPersister
	repl   *testReplicator
}

func newTestFixture(t *testing.T, initial map[string]string, invariants ...Invariant) testFixture {
	t.Helper()
	auth := &testAuthenticator{}
	store := &testPersister{}
	repl := &testReplicator{}
	entity, err := NewEntity(Config{
		Identity:      Identity{RootCID: "root:test-entity", NodeID: "node:test", PeerID: "peer:test"},
		Authority:     NewAuthority("owner", map[string][]string{"worker": {"write"}}),
		Initial:       initial,
		Authenticator: auth,
		Persister:     store,
		Replicator:    repl,
		Invariants:    invariants,
	})
	if err != nil {
		t.Fatalf("NewEntity() error = %v", err)
	}
	return testFixture{entity: entity, auth: auth, store: store, repl: repl}
}

func validRequest(id string, expected uint64, operation TransitionOperation) TransitionRequest {
	return TransitionRequest{ID: id, ActorID: "worker", Capability: "write", ExpectedVersion: expected, Operation: operation}
}

func setValue(key, value string) TransitionOperation {
	return testOperation(func(state *MutableState) error {
		state.Set(key, value)
		return nil
	})
}

func TestNewEntityRequiresExplicitIdentityAndAdapters(t *testing.T) {
	// ES: Una entidad no debe aparentar estar lista si carece de frontera de confianza
	// o de los adaptadores que definen el destino de sus transiciones.
	// EN: An entity must not appear ready when it lacks trust boundaries or the adapters
	// that define where its transitions go.
	base := Config{
		Identity:      Identity{RootCID: "root:test", NodeID:"node:test", PeerID:"peer:test"},
		Authority:     NewAuthority("owner", nil),
		Authenticator: &testAuthenticator{},
		Persister:     &testPersister{},
		Replicator:    &testReplicator{},
	}
	cases := []struct {
		name   string
		mutate func(*Config)
	}{
		{name: "missing root identity", mutate: func(c *Config) { c.Identity.RootCID = "" }},
		{name: "missing authenticator", mutate: func(c *Config) { c.Authenticator = nil }},
		{name: "missing persister", mutate: func(c *Config) { c.Persister = nil }},
		{name: "missing replicator", mutate: func(c *Config) { c.Replicator = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := base
			tc.mutate(&config)
			if _, err := NewEntity(config); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("NewEntity() error = %v, want %v", err, ErrInvalidConfig)
			}
		})
	}
}

func TestNewEntityCopiesInitialMemoryAndChecksInitialInvariants(t *testing.T) {
	// ES: La memoria de configuración no puede seguir siendo una ruta de escritura
	// después de construir la entidad; además, las invariantes rigen desde la versión 0.
	// EN: Configuration memory must not remain a write path after construction; invariants
	// also apply from version zero.
	initial := map[string]string{"status": "ready"}
	fixture := newTestFixture(t, initial)
	initial["status"] = "corrupted outside entity"
	if got, _ := fixture.entity.Snapshot().Value("status"); got != "ready" {
		t.Fatalf("initial memory was not copied: got %q", got)
	}

	_, err := NewEntity(Config{
		Identity:      Identity{RootCID: "root:invalid", NodeID:"node:invalid", PeerID:"peer:invalid"},
		Authority:     NewAuthority("owner", nil),
		Authenticator: &testAuthenticator{},
		Persister:     &testPersister{},
		Replicator:    &testReplicator{},
		Initial:       map[string]string{"quantity": "-1"},
		Invariants: []Invariant{func(snapshot Snapshot) error {
			if quantity, _ := snapshot.Value("quantity"); quantity == "-1" {
				return errors.New("negative quantity")
			}
			return nil
		}},
	})
	if err == nil || !containsText(err.Error(), "invalid initial state") {
		t.Fatalf("NewEntity() error = %v, want initial invariant rejection", err)
	}
}

func TestRequestTransitionRejectsIncompleteProposal(t *testing.T) {
	// ES: Una propuesta incompleta no debe invocar autenticación ni adaptadores.
	// EN: An incomplete proposal must not invoke authentication or adapters.
	fixture := newTestFixture(t, nil)
	cases := []TransitionRequest{
		{},
		{ActorID: "worker", Capability: "write", Operation: setValue("x", "y")},
		{ID: "id", Capability: "write", Operation: setValue("x", "y")},
		{ID: "id", ActorID: "worker", Operation: setValue("x", "y")},
		{ID: "id", ActorID: "worker", Capability: "write"},
	}
	for index, request := range cases {
		if _, err := fixture.entity.RequestTransition(context.Background(), request); !errors.Is(err, ErrInvalidProposal) {
			t.Errorf("case %d error = %v, want %v", index, err, ErrInvalidProposal)
		}
	}
	if fixture.auth.callCount() != 0 || len(fixture.store.snapshot()) != 1 || len(fixture.repl.snapshot()) != 1 {
		t.Fatal("incomplete proposal crossed an adapter boundary beyond genesis")
	}
}

func TestRequestTransitionChecksAuthenticationAuthorityAndVersionBeforeExecution(t *testing.T) {
	// ES: Actor, autoridad/capacidad y versión son barreras anteriores a la ejecución;
	// una operación rechazada no debe siquiera modificar su borrador local.
	// EN: Actor authentication, authority/capability, and version are gates before
	// execution; a rejected request must not execute even against its local draft.
	t.Run("authentication failure", func(t *testing.T) {
		fixture := newTestFixture(t, map[string]string{"value": "before"})
		fixture.auth.err = errors.New("identity proof rejected")
		operationRan := false
		request := validRequest("auth-fail", 0, testOperation(func(state *MutableState) error {
			operationRan = true
			state.Set("value", "after")
			return nil
		}))
		if _, err := fixture.entity.RequestTransition(context.Background(), request); err == nil || !containsText(err.Error(), "actor authentication") {
			t.Fatalf("RequestTransition() error = %v, want authentication failure", err)
		}
		if operationRan {
			t.Fatal("operation ran after authentication failed")
		}
		assertUnchanged(t, fixture, "before", 0)
	})

	t.Run("authority or capability failure", func(t *testing.T) {
		fixture := newTestFixture(t, map[string]string{"value": "before"})
		request := validRequest("unauthorized", 0, setValue("value", "after"))
		request.ActorID = "unknown-actor"
		if _, err := fixture.entity.RequestTransition(context.Background(), request); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("RequestTransition() error = %v, want %v", err, ErrUnauthorized)
		}
		assertUnchanged(t, fixture, "before", 0)
	})

	t.Run("stale version", func(t *testing.T) {
		fixture := newTestFixture(t, map[string]string{"value": "before"})
		operationRan := false
		request := validRequest("stale", 7, testOperation(func(state *MutableState) error {
			operationRan = true
			state.Set("value", "after")
			return nil
		}))
		if _, err := fixture.entity.RequestTransition(context.Background(), request); !errors.Is(err, ErrStaleVersion) {
			t.Fatalf("RequestTransition() error = %v, want %v", err, ErrStaleVersion)
		}
		if operationRan {
			t.Fatal("operation ran with a stale expected version")
		}
		assertUnchanged(t, fixture, "before", 0)
	})
}

func TestRequestTransitionDiscardsDraftOnOperationOrInvariantFailure(t *testing.T) {
	// ES: Los cambios de una operación y las invariantes se evalúan sobre una copia;
	// cualquier rechazo deja memoria, versión e historial confirmados intactos.
	// EN: Operations and invariants work on a copy; any rejection leaves committed memory,
	// version, and history unchanged.
	t.Run("operation error", func(t *testing.T) {
		fixture := newTestFixture(t, map[string]string{"value": "before"})
		request := validRequest("operation-fail", 0, testOperation(func(state *MutableState) error {
			state.Set("value", "draft only")
			return errors.New("domain execution failed")
		}))
		if _, err := fixture.entity.RequestTransition(context.Background(), request); err == nil || !containsText(err.Error(), "execute transition") {
			t.Fatalf("RequestTransition() error = %v, want operation failure", err)
		}
		assertUnchanged(t, fixture, "before", 0)
	})

	t.Run("invariant rejection", func(t *testing.T) {
		fixture := newTestFixture(t, map[string]string{"quantity": "5"}, func(snapshot Snapshot) error {
			if quantity, _ := snapshot.Value("quantity"); quantity == "-1" {
				return errors.New("quantity cannot be negative")
			}
			return nil
		})
		request := validRequest("invariant-fail", 0, setValue("quantity", "-1"))
		if _, err := fixture.entity.RequestTransition(context.Background(), request); err == nil || !containsText(err.Error(), "invariant rejected transition") {
			t.Fatalf("RequestTransition() error = %v, want invariant rejection", err)
		}
		assertUnchanged(t, fixture, "5", 0)
	})
}

func TestRequestTransitionRequiresPersistenceAndReplicationBeforeCommit(t *testing.T) {
	// ES: El estado local se confirma únicamente tras ambas fronteras. Si replicación
	// falla después de persistir, la prueba documenta la situación parcial sin fingir
	// rollback remoto: la memoria local y el historial siguen sin avanzar.
	// EN: Local state commits only after both boundaries. If replication fails after
	// persistence, the test records that partial situation without pretending to roll
	// back remote storage: local memory and history still do not advance.
	t.Run("persistence failure", func(t *testing.T) {
		fixture := newTestFixture(t, map[string]string{"value": "before"})
		fixture.store.err = errors.New("disk unavailable")
		if _, err := fixture.entity.RequestTransition(context.Background(), validRequest("persist-fail", 0, setValue("value", "after"))); err == nil || !containsText(err.Error(), "persist transition") {
			t.Fatalf("RequestTransition() error = %v, want persistence failure", err)
		}
		assertUnchanged(t, fixture, "before", 0)
		if len(fixture.repl.snapshot()) != 1 {
			t.Fatal("replication ran after persistence failed; expected genesis only")
		}
	})

	t.Run("replication failure", func(t *testing.T) {
		fixture := newTestFixture(t, map[string]string{"value": "before"})
		fixture.repl.err = errors.New("replica unavailable")
		request := validRequest("replicate-fail", 0, setValue("value", "after"))
		if _, err := fixture.entity.RequestTransition(context.Background(), request); err == nil || !containsText(err.Error(), "replicate transition") {
			t.Fatalf("RequestTransition() error = %v, want replication failure", err)
		}
		assertUnchanged(t, fixture, "before", 0)
		if got := len(fixture.store.snapshot()); got != 2 {
			t.Fatalf("persisted records = %d, want 2 including genesis before replication failure", got)
		}
		if _, err := fixture.entity.RequestTransition(context.Background(), validRequest("different", 0, setValue("value", "fork"))); !errors.Is(err, ErrPendingTransition) {
			t.Fatalf("proposal while replication pending = %v, want ErrPendingTransition", err)
		}
		fixture.repl.err = nil
		if _, err := fixture.entity.RequestTransition(context.Background(), request); err != nil {
			t.Fatalf("retry pending transition: %v", err)
		}
		if got := fixture.entity.Snapshot(); got.Version != 1 {
			t.Fatalf("retry did not commit pending transition; version = %d", got.Version)
		}
		if got := len(fixture.store.snapshot()); got != 2 {
			t.Fatalf("retry appended a duplicate durable record: count = %d", got)
		}
	})
}

func TestSnapshotDataAndHistoryAreDefensiveCopies(t *testing.T) {
	// ES: Las lecturas no deben convertirse en rutas laterales para mutar memoria ni
	// alterar evidencia que ya forma parte de la historia confirmada.
	// EN: Reads must not become side channels for mutating memory or changing evidence
	// already included in committed history.
	fixture := newTestFixture(t, map[string]string{"value": "stable"})
	snapshot := fixture.entity.Snapshot()
	data := snapshot.Data()
	data["value"] = "tampered"
	data["new"] = "injected"
	if got, _ := fixture.entity.Snapshot().Value("value"); got != "stable" {
		t.Fatalf("entity changed through Snapshot.Data(): %q", got)
	}
	if _, exists := fixture.entity.Snapshot().Value("new"); exists {
		t.Fatal("entity accepted an injected key through Snapshot.Data()")
	}
	if _, err := fixture.entity.RequestTransition(context.Background(), validRequest("history-copy", 0, setValue("value", "committed"))); err != nil {
		t.Fatalf("RequestTransition() error = %v", err)
	}
	history := fixture.entity.History()
	history[0].Hash = "tampered"
	if got := fixture.entity.History()[0].Hash; got == "tampered" {
		t.Fatal("entity history changed through returned slice")
	}
}

func TestSuccessfulTransitionsPersistReplicateAndChainCausalEvidence(t *testing.T) {
	// ES: Una transición aceptada genera el mismo registro para persistencia y réplica,
	// avanza exactamente una versión y enlaza su hash con la evidencia anterior.
	// EN: An accepted transition produces the same record for persistence and replication,
	// advances exactly one version, and links its hash to preceding evidence.
	fixture := newTestFixture(t, map[string]string{"value": "initial"})
	first, err := fixture.entity.RequestTransition(context.Background(), validRequest("transition-1", 0, setValue("value", "one")))
	if err != nil {
		t.Fatalf("first RequestTransition() error = %v", err)
	}
	second, err := fixture.entity.RequestTransition(context.Background(), validRequest("transition-2", 1, setValue("value", "two")))
	if err != nil {
		t.Fatalf("second RequestTransition() error = %v", err)
	}
	genesisHash := fixture.store.snapshot()[0].Evidence.Hash
	if first.FromVersion != 0 || first.ToVersion != 1 || first.PreviousHash != genesisHash {
		t.Fatalf("first evidence has unexpected causal position: %+v", first)
	}
	if second.FromVersion != 1 || second.ToVersion != 2 || second.PreviousHash != first.Hash {
		t.Fatalf("second evidence does not link to first: %+v", second)
	}
	if snapshot := fixture.entity.Snapshot(); snapshot.Version != 2 {
		t.Fatalf("committed version = %d, want 2", snapshot.Version)
	} else if value, _ := snapshot.Value("value"); value != "two" {
		t.Fatalf("committed value = %q, want two", value)
	}
	if got := fixture.entity.Identity().RootCID; got != "root:test-entity" {
		t.Fatalf("RootCID = %q, want root:test-entity", got)
	}
	persisted, replicated := fixture.store.snapshot(), fixture.repl.snapshot()
	if len(persisted) != 3 || len(replicated) != 3 {
		t.Fatalf("adapter record counts = persisted %d, replicated %d; want 3 including genesis", len(persisted), len(replicated))
	}
	for index := range persisted {
		if persisted[index].Evidence.Hash != replicated[index].Evidence.Hash {
			t.Errorf("record %d differs across persistence and replication", index)
		}
	}
	if got := fixture.entity.History(); !reflect.DeepEqual(got, []Evidence{first, second}) {
		t.Fatalf("History() = %#v, want committed evidence sequence", got)
	}
}

func TestConcurrentProposalsWithSameExpectedVersionCommitAtMostOnce(t *testing.T) {
	// ES: El mutex de la entidad serializa propuestas locales. Dos propuestas que
	// parten de la misma versión no pueden ambas confirmar esa versión.
	// EN: The entity mutex serializes local proposals. Two proposals based on the same
	// version cannot both commit from that version.
	fixture := newTestFixture(t, nil)
	start := make(chan struct{})
	results := make(chan error, 2)
	var workers sync.WaitGroup
	for _, id := range []string{"concurrent-a", "concurrent-b"} {
		workers.Add(1)
		go func(transitionID string) {
			defer workers.Done()
			<-start
			_, err := fixture.entity.RequestTransition(context.Background(), validRequest(transitionID, 0, setValue("winner", transitionID)))
			results <- err
		}(id)
	}
	close(start)
	workers.Wait()
	close(results)
	successes, stale := 0, 0
	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, ErrStaleVersion):
			stale++
		default:
			t.Fatalf("concurrent transition returned unexpected error: %v", err)
		}
	}
	if successes != 1 || stale != 1 {
		t.Fatalf("successful/stale proposals = %d/%d, want 1/1", successes, stale)
	}
	if got := fixture.entity.Snapshot().Version; got != 1 {
		t.Fatalf("committed version = %d, want 1", got)
	}
	if got := len(fixture.entity.History()); got != 1 {
		t.Fatalf("history length = %d, want 1", got)
	}
}

func assertUnchanged(t *testing.T, fixture testFixture, expectedValue string, expectedVersion uint64) {
	t.Helper()
	snapshot := fixture.entity.Snapshot()
	if snapshot.Version != expectedVersion {
		t.Errorf("committed version = %d, want %d", snapshot.Version, expectedVersion)
	}
	if expectedValue != "" {
		for _, key := range []string{"value", "quantity"} {
			if got, exists := snapshot.Value(key); exists && got != expectedValue {
				t.Errorf("committed %s = %q, want %q", key, got, expectedValue)
			}
		}
	}
	if got := len(fixture.entity.History()); got != 0 {
		t.Errorf("history length = %d, want 0 after rejected transition", got)
	}
}

func containsText(value, fragment string) bool { return fmt.Sprint(value) != "" && len(fragment) > 0 && contains(value, fragment) }

func contains(value, fragment string) bool {
	for index := 0; index+len(fragment) <= len(value); index++ {
		if value[index:index+len(fragment)] == fragment {
			return true
		}
	}
	return false
}
