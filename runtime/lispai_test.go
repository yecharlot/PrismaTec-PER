package per

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestLispAIProducesTransitionPlanWithoutMutatingSnapshot(t *testing.T) {
	program, err := CompileLispAI(`(begin (define current (get "status")) (if (equal? current "ready") (propose-set "status" "running") (propose-set "status" "waiting")))`)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := Snapshot{Version: 4, values: map[string]string{"status": "ready"}}
	result, err := program.Evaluate(context.Background(), snapshot, LispLimits{MaxSteps: 100, MaxDepth: 32})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.values["status"] != "ready" {
		t.Fatalf("evaluation mutated source snapshot: %#v", snapshot.values)
	}
	if len(result.Mutations) != 1 || result.Mutations[0].Key != "status" || result.Mutations[0].Value != "running" {
		t.Fatalf("unexpected transition plan: %#v", result.Mutations)
	}
}

func TestLispAIQuotedCodeCanBeEvaluatedAsData(t *testing.T) {
	program, err := CompileLispAI(`(eval (quote (propose-set "mode" "symbolically-built")))`)
	if err != nil {
		t.Fatal(err)
	}
	result, err := program.Evaluate(context.Background(), Snapshot{}, LispLimits{MaxSteps: 100, MaxDepth: 32})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Mutations) != 1 || result.Mutations[0].Value != "symbolically-built" {
		t.Fatalf("quoted program did not produce mutation plan: %#v", result)
	}
}

func TestLispAIDefineLambdaAndApply(t *testing.T) {
	program, err := CompileLispAI(`(begin (define make-value (lambda (x) (propose-set "generated" x))) (apply make-value (list "from-lambda")))`)
	if err != nil {
		t.Fatal(err)
	}
	result, err := program.Evaluate(context.Background(), Snapshot{}, LispLimits{MaxSteps: 100, MaxDepth: 32})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Mutations) != 1 || result.Mutations[0].Value != "from-lambda" {
		t.Fatalf("lambda did not produce plan: %#v", result.Mutations)
	}
}

func TestLispAIRejectsUnresolvedZyrionBranch(t *testing.T) {
	program, err := CompileLispAI(`(if condition "yes" "no")`)
	if err != nil {
		t.Fatal(err)
	}
	evaluation := &lispEvaluation{
		ctx: context.Background(),
		snapshot: map[string]string{},
		limits: LispLimits{MaxSteps: 20, MaxDepth: 10},
		env: &lispEnvironment{values: map[string]any{"condition": ZyrionIndeterminate}},
	}
	_, err = evaluation.evaluate(program.root, 0)
	if !errors.Is(err, ErrLispIndeterminateCondition) {
		t.Fatalf("error = %v, want unresolved Zyrion condition", err)
	}
}

func TestLispAIEnforcesEvaluationLimits(t *testing.T) {
	program, err := CompileLispAI(`(begin "a" "b" "c")`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = program.Evaluate(context.Background(), Snapshot{}, LispLimits{MaxSteps: 2, MaxDepth: 10})
	if !errors.Is(err, ErrLispStepLimit) {
		t.Fatalf("error = %v, want step limit", err)
	}
}

func TestLispAIRejectsMalformedAndUnboundPrograms(t *testing.T) {
	if _, err := CompileLispAI(`(begin "unclosed"`); !errors.Is(err, ErrLispSyntax) {
		t.Fatalf("malformed syntax error = %v", err)
	}
	program, err := CompileLispAI(`(missing "value")`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := program.Evaluate(context.Background(), Snapshot{}, LispLimits{MaxSteps: 20, MaxDepth: 10}); !errors.Is(err, ErrLispEvaluation) {
		t.Fatalf("unbound form error = %v", err)
	}
}

func TestLispAIPlanOnlyTakesEffectThroughRequestTransition(t *testing.T) {
	program, err := CompileLispAI(`(propose-set "status" "changed")`)
	if err != nil {
		t.Fatal(err)
	}
	result, err := program.Evaluate(context.Background(), Snapshot{Version: 0, values: map[string]string{"status": "before"}}, LispLimits{MaxSteps: 20, MaxDepth: 10})
	if err != nil {
		t.Fatal(err)
	}
	entity, err := NewEntity(Config{
		Identity: Identity{RootCID: "root:lisp-plan", NodeID: "node:lisp-plan", PeerID: "peer:lisp-plan"},
		Authority: NewAuthority("owner", map[string][]string{"owner": {"lisp.execute"}}),
		Initial: map[string]string{"status": "before"},
		Authenticator: allowAllAuthenticator{},
		Persister: discardPersister{},
		Replicator: discardReplicator{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entity.RequestTransition(context.Background(), TransitionRequest{
		ID: "lisp-plan-1", ActorID: "owner", Capability: "lisp.execute",
		ExpectedVersion: 0, Operation: result.Operation(),
	}); err != nil {
		t.Fatal(err)
	}
	if got, _ := entity.Snapshot().Value("status"); got != "changed" {
		t.Fatalf("committed value = %q, want changed", got)
	}
}


func TestLISPAIReadsExecutesAndEvolvesVersionedContent(t *testing.T) {
	ctx := context.Background()
	const root RootCID = "root:lispai-content"
	contentStore, err := OpenFileContentStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	journal := &testPersister{}
	entity, err := NewEntity(Config{
		Identity: Identity{RootCID:root, NodeID:"node:lispai", PeerID:"peer:lispai"},
		Authority: NewAuthority("owner", map[string][]string{"worker":{"write"}}),
		Authenticator: &testAuthenticator{}, Persister:journal, Replicator:&testReplicator{},
		ContentStore:contentStore,
	})
	if err != nil { t.Fatal(err) }

	settings, err := StoreContentEntry(ctx, contentStore, "settings.txt", "text/plain", []byte("base"))
	if err != nil { t.Fatal(err) }
	programEntry, err := StoreContentEntry(ctx, contentStore, "programs/next.lisp", "text/plain", []byte(`(propose-set "loaded" "from-content")`))
	if err != nil { t.Fatal(err) }
	manifest, err := NewContentManifest(root, 1, []ContentEntry{settings, programEntry})
	if err != nil { t.Fatal(err) }
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID:"seed-content", ActorID:"worker", Capability:"write", ExpectedVersion:0,
		Operation:ContentManifestTransition{Manifest:manifest},
	}); err != nil { t.Fatal(err) }

	source := `(begin
		(define current (content-get "settings.txt"))
		(propose-content-set "settings.txt" "text/plain" (string-append current "-v2"))
		(propose-set "status" "updated")
		(load-content "programs/next.lisp"))`
	program, err := CompileLispAI(source)
	if err != nil { t.Fatal(err) }
	result, err := program.EvaluateWithContent(ctx, entity.Snapshot(), root, contentStore, LispLimits{MaxSteps:200,MaxDepth:64})
	if err != nil { t.Fatal(err) }
	if result.ContentManifest == nil || result.ExpectedVersion != 1 { t.Fatalf("content-aware plan missing version binding: %+v", result) }
	if len(result.Mutations) != 2 { t.Fatalf("mutations from main and loaded program = %d, want 2: %+v", len(result.Mutations), result.Mutations) }
	if _, err := entity.RequestTransition(ctx, TransitionRequest{
		ID:"lispai-content-evolution", ActorID:"worker", Capability:"write", ExpectedVersion:1,
		Operation:result.Operation(),
	}); err != nil { t.Fatal(err) }

	snapshot := entity.Snapshot()
	if snapshot.Version != 2 || snapshot.ContentManifestCID == "" { t.Fatalf("entity did not commit LISPAI content plan: %+v", snapshot) }
	if got, _ := snapshot.Value("status"); got != "updated" { t.Fatalf("status = %q, want updated", got) }
	if got, _ := snapshot.Value("loaded"); got != "from-content" { t.Fatalf("loaded = %q, want from-content", got) }
	verified, err := loadVerifiedContentManifest(ctx, contentStore, root, snapshot.Version, snapshot.ContentManifestCID)
	if err != nil { t.Fatal(err) }
	var updated ContentEntry
	for _, entry := range verified.Entries { if entry.Path == "settings.txt" { updated = entry } }
	block, err := contentStore.Get(ctx, updated.CID)
	if err != nil { t.Fatal(err) }
	if string(block) != "base-v2" { t.Fatalf("evolved content = %q, want base-v2", block) }
}

func TestLISPAIContentPlanCannotBeAppliedToAnotherEntityVersion(t *testing.T) {
	ctx := context.Background()
	const root RootCID = "root:lispai-stale-content"
	contentStore, err := OpenFileContentStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	persister := &testPersister{}
	entity, err := NewEntity(Config{
		Identity: Identity{RootCID:root, NodeID:"node:lispai", PeerID:"peer:lispai"},
		Authority: NewAuthority("owner", map[string][]string{"worker":{"write"}}),
		Authenticator:&testAuthenticator{}, Persister:persister, Replicator:&testReplicator{}, ContentStore:contentStore,
	})
	if err != nil { t.Fatal(err) }
	program, err := CompileLispAI(`(propose-content-set "code.lisp" "text/plain" "(propose-set \"x\" \"y\")")`)
	if err != nil { t.Fatal(err) }
	plan, err := program.EvaluateWithContent(ctx, entity.Snapshot(), root, contentStore, LispLimits{MaxSteps:100,MaxDepth:32})
	if err != nil { t.Fatal(err) }
	if _, err := entity.RequestTransition(ctx, TransitionRequest{ID:"advance-first",ActorID:"worker",Capability:"write",ExpectedVersion:0,Operation:setValue("x","first")}); err != nil { t.Fatal(err) }
	_, err = entity.RequestTransition(ctx, TransitionRequest{ID:"stale-content-plan",ActorID:"worker",Capability:"write",ExpectedVersion:1,Operation:plan.Operation()})
	if !errors.Is(err, ErrStaleVersion) { t.Fatalf("stale LISPAI content plan error = %v, want ErrStaleVersion", err) }
	if entity.Snapshot().Version != 1 { t.Fatal("stale LISPAI plan changed entity version") }
}

func TestLISPAIContentBuiltinsRequireExplicitReadOnlyContentContext(t *testing.T) {
	program, err := CompileLispAI(`(content-get "secret.txt")`)
	if err != nil { t.Fatal(err) }
	_, err = program.Evaluate(context.Background(), Snapshot{}, LispLimits{MaxSteps:20,MaxDepth:10})
	if !errors.Is(err, ErrContentStoreRequired) { t.Fatalf("content read without store error = %v, want ErrContentStoreRequired", err) }
}


func TestLISPAIMacrosExpandSymbolicCodeWithoutPersistentEffects(t *testing.T) {
	source := `(begin
		(defmacro choose-if (condition body)
			(quasiquote (if (unquote condition) (unquote body) false)))
		(define expanded (macroexpand-1 (quote (choose-if true (+ 20 22)))))
		(eval expanded))`
	program, err := CompileLispAI(source)
	if err != nil { t.Fatal(err) }
	result, err := program.Evaluate(context.Background(), Snapshot{}, LispLimits{MaxSteps:300,MaxDepth:64,MaxCallDepth:32})
	if err != nil { t.Fatal(err) }
	if result.Value != int64(42) { t.Fatalf("macro result = %#v, want 42", result.Value) }
	if len(result.Mutations) != 0 { t.Fatalf("macro expansion unexpectedly proposed persistent mutations: %+v", result.Mutations) }
}

func TestLISPAIMacroCannotProposePersistentEffects(t *testing.T) {
	program, err := CompileLispAI(`(begin
		(defmacro forbidden ()
			(begin (propose-set "secret" "changed") (quasiquote true)))
		(forbidden))`)
	if err != nil { t.Fatal(err) }
	_, err = program.Evaluate(context.Background(), Snapshot{}, LispLimits{MaxSteps:100,MaxDepth:32})
	if !errors.Is(err, ErrLispMacroEffect) { t.Fatalf("macro effect error = %v, want ErrLispMacroEffect", err) }
}

func TestLISPAIVersionedModulesRequireExplicitExports(t *testing.T) {
	ctx := context.Background()
	const root RootCID = "root:lispai-modules"
	contentStore, err := OpenFileContentStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	journal := &testPersister{}
	entity, err := NewEntity(Config{
		Identity:Identity{RootCID:root,NodeID:"node:modules",PeerID:"peer:modules"},
		Authority:NewAuthority("owner",map[string][]string{"worker":{"write"}}),
		Authenticator:&testAuthenticator{},Persister:journal,Replicator:&testReplicator{},ContentStore:contentStore,
	})
	if err != nil { t.Fatal(err) }
	moduleEntry, err := StoreContentEntry(ctx,contentStore,"modules/math.lisp","text/plain",[]byte(`(module "math" (export inc) (define hidden 999) (defun inc (n) (+ n 1)))`))
	if err != nil { t.Fatal(err) }
	manifest, err := NewContentManifest(root,1,[]ContentEntry{moduleEntry})
	if err != nil { t.Fatal(err) }
	if _, err := entity.RequestTransition(ctx,TransitionRequest{ID:"module-source",ActorID:"worker",Capability:"write",ExpectedVersion:0,Operation:ContentManifestTransition{Manifest:manifest}}); err != nil { t.Fatal(err) }

	program, err := CompileLispAI(`(begin
		(define math (load-module "modules/math.lisp"))
		(import-module math "inc" "increment")
		(increment 41))`)
	if err != nil { t.Fatal(err) }
	result, err := program.EvaluateWithContent(ctx,entity.Snapshot(),root,contentStore,LispLimits{MaxSteps:300,MaxDepth:64,MaxCallDepth:32})
	if err != nil { t.Fatal(err) }
	if result.Value != int64(42) { t.Fatalf("module function result = %#v, want 42",result.Value) }

	privateAccess, err := CompileLispAI(`(begin (define math (load-module "modules/math.lisp")) (module-ref math "hidden"))`)
	if err != nil { t.Fatal(err) }
	if _, err := privateAccess.EvaluateWithContent(ctx,entity.Snapshot(),root,contentStore,LispLimits{MaxSteps:200,MaxDepth:64}); !errors.Is(err,ErrLispModule) {
		t.Fatalf("private module symbol access error = %v, want ErrLispModule",err)
	}
}


func TestLISPAIRejectsCyclicVersionedModuleDependencies(t *testing.T) {
	ctx := context.Background()
	const root RootCID = "root:lispai-module-cycle"
	contentStore, err := OpenFileContentStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	journal := &testPersister{}
	entity, err := NewEntity(Config{
		Identity:Identity{RootCID:root,NodeID:"node:module-cycle",PeerID:"peer:module-cycle"},
		Authority:NewAuthority("owner",map[string][]string{"worker":{"write"}}),
		Authenticator:&testAuthenticator{},Persister:journal,Replicator:&testReplicator{},ContentStore:contentStore,
	})
	if err != nil { t.Fatal(err) }
	a, err := StoreContentEntry(ctx,contentStore,"modules/a.lisp","text/plain",[]byte(`(module "a" (export f) (define b (load-module "modules/b.lisp")) (defun f () 1))`))
	if err != nil { t.Fatal(err) }
	b, err := StoreContentEntry(ctx,contentStore,"modules/b.lisp","text/plain",[]byte(`(module "b" (export g) (define a (load-module "modules/a.lisp")) (defun g () 2))`))
	if err != nil { t.Fatal(err) }
	manifest, err := NewContentManifest(root,1,[]ContentEntry{a,b})
	if err != nil { t.Fatal(err) }
	if _, err := entity.RequestTransition(ctx,TransitionRequest{ID:"module-cycle-content",ActorID:"worker",Capability:"write",ExpectedVersion:0,Operation:ContentManifestTransition{Manifest:manifest}}); err != nil { t.Fatal(err) }
	program, err := CompileLispAI(`(load-module "modules/a.lisp")`)
	if err != nil { t.Fatal(err) }
	_, err = program.EvaluateWithContent(ctx,entity.Snapshot(),root,contentStore,LispLimits{MaxSteps:300,MaxDepth:64,MaxCallDepth:32})
	if !errors.Is(err,ErrLispModule) { t.Fatalf("cyclic module load error = %v, want ErrLispModule",err) }
}


func TestLISPAITypedRecordsAndMapsRoundTripThroughJSON(t *testing.T) {
	program, err := CompileLispAI(`(begin
		(define spec (record "EntitySpec" "name" "inventory" "enabled" true "limits" (map "max" 10)))
		(define encoded (to-json spec))
		(define decoded (from-json encoded))
		(define changed (record-set decoded "name" "warehouse"))
		(list (record-type changed) (record-get changed "name") (map-get (record-get changed "limits") "max")))`)
	if err != nil { t.Fatal(err) }
	result, err := program.Evaluate(context.Background(),Snapshot{},LispLimits{MaxSteps:300,MaxDepth:64,MaxCollectionSize:100})
	if err != nil { t.Fatal(err) }
	values, ok := result.Value.([]any)
	if !ok || len(values)!=3 || values[0]!="EntitySpec" || values[1]!="warehouse" || values[2]!=int64(10) {
		t.Fatalf("typed record round-trip = %#v, want [EntitySpec warehouse 10]",result.Value)
	}
}

func TestLISPAIMapUpdatesArePersistentAndJSONDepthIsBounded(t *testing.T) {
	program, err := CompileLispAI(`(begin
		(define original (map "a" 1))
		(define updated (map-set original "b" 2))
		(list (map-get original "b") (map-get updated "b")))`)
	if err != nil { t.Fatal(err) }
	result, err := program.Evaluate(context.Background(),Snapshot{},LispLimits{MaxSteps:100,MaxDepth:32})
	if err != nil { t.Fatal(err) }
	values, ok := result.Value.([]any)
	if !ok || len(values)!=2 || values[0]!=nil || values[1]!=int64(2) { t.Fatalf("persistent map update = %#v",result.Value) }

	deep, err := CompileLispAI(`(from-json "{\"a\":{\"b\":{\"c\":1}}}")`)
	if err != nil { t.Fatal(err) }
	if _, err := deep.Evaluate(context.Background(),Snapshot{},LispLimits{MaxSteps:100,MaxDepth:2}); !errors.Is(err,ErrLispDepthLimit) {
		t.Fatalf("deep JSON error = %v, want ErrLispDepthLimit",err)
	}
}


func TestLISPAIMapsAcceptQuotedSymbolKeys(t *testing.T) {
	program, err := CompileLispAI(`(begin (define values (map (quote answer) 42)) (map-get values (quote answer)))`)
	if err != nil { t.Fatal(err) }
	result, err := program.Evaluate(context.Background(),Snapshot{},LispLimits{MaxSteps:100,MaxDepth:32})
	if err != nil { t.Fatal(err) }
	if result.Value != int64(42) { t.Fatalf("quoted symbol map lookup = %#v, want 42",result.Value) }
}


func TestLISPAIDeclarativeSchemasValidateTypedRecords(t *testing.T) {
	program,err:=CompileLispAI(`(begin
		(deftype "inventory.item@1"
			(field "sku" string required (min-length 2))
			(field "quantity" integer required (min 0) (max 500))
			(field "status" string optional (one-of "available" "held")))
		(define item (record "inventory.item@1" "sku" "A-1" "quantity" 12 "status" "available"))
		(validate-record item))`)
	if err!=nil{t.Fatal(err)}
	result,err:=program.Evaluate(context.Background(),Snapshot{},LispLimits{MaxSteps:300,MaxDepth:64})
	if err!=nil{t.Fatal(err)}
	if result.Value!=true||len(result.Schemas)!=1{t.Fatalf("schema evaluation = %#v; schemas=%+v",result.Value,result.Schemas)}
	if result.Schemas[0].Version!=1||!strings.HasPrefix(result.Schemas[0].Fingerprint,"sha256:"){t.Fatalf("schema identity/fingerprint missing: %+v",result.Schemas[0])}
}

func TestLISPAIRejectsSchemaViolationsAndUnknownTypes(t *testing.T) {
	for _,source:=range []string{
		`(begin (deftype "stock.item@1" (field "quantity" integer required (min 0))) (record "stock.item@1" "quantity" -1))`,
		`(begin (deftype "stock.item@1" (field "quantity" integer required)) (record "stock.item@1" "quantity" 1 "extra" true))`,
		`(begin (deftype "stock.item@1" (field "quantity" integer required)) (record "stock.item@2" "quantity" 1))`,
	}{
		program,err:=CompileLispAI(source);if err!=nil{t.Fatal(err)}
		if _,err=program.Evaluate(context.Background(),Snapshot{},LispLimits{MaxSteps:200,MaxDepth:64});!errors.Is(err,ErrLispSchemaValidation)&&!errors.Is(err,ErrLispSchemaUnknown){t.Fatalf("schema violation error = %v",err)}
	}
}

func TestLISPAIRecordSetRevalidatesSchemaAndPreservesOriginal(t *testing.T) {
	program,err:=CompileLispAI(`(begin
		(deftype "stock.item@1" (field "quantity" integer required (min 0)))
		(define original (record "stock.item@1" "quantity" 4))
		(record-set original "quantity" -2))`)
	if err!=nil{t.Fatal(err)}
	if _,err=program.Evaluate(context.Background(),Snapshot{},LispLimits{MaxSteps:200,MaxDepth:64});!errors.Is(err,ErrLispSchemaValidation){t.Fatalf("invalid record-set error = %v",err)}
}

func TestLISPAIPreviewMigrationIsPureAndValidatesTarget(t *testing.T) {
	program,err:=CompileLispAI(`(begin
		(deftype "inventory.item@1" (field "sku" string required) (field "count" integer required (min 0)))
		(deftype "inventory.item@2" (field "sku" string required) (field "quantity" integer required (min 0)) (field "state" string required (one-of "available" "held")))
		(defmigration "inventory.item@1" "inventory.item@2" (old)
			(record "inventory.item@2"
				"sku" (record-get old "sku")
				"quantity" (record-get old "count")
				"state" "available"))
		(preview-migration (record "inventory.item@1" "sku" "A-1" "count" 7) "inventory.item@2"))`)
	if err!=nil{t.Fatal(err)}
	result,err:=program.Evaluate(context.Background(),Snapshot{},LispLimits{MaxSteps:500,MaxDepth:96,MaxCallDepth:32})
	if err!=nil{t.Fatal(err)}
	record,ok:=result.Value.(LispRecord)
	if !ok||record.Type!="inventory.item@2"||record.Fields["quantity"]!=int64(7){t.Fatalf("migration preview = %#v",result.Value)}
	if len(result.Mutations)!=0{t.Fatalf("migration preview proposed persistent effects: %+v",result.Mutations)}
}

func TestLISPAIMigrationCannotProposePersistentEffects(t *testing.T) {
	program,err:=CompileLispAI(`(begin
		(deftype "asset@1" (field "name" string required))
		(deftype "asset@2" (field "name" string required))
		(defmigration "asset@1" "asset@2" (old)
			(begin (propose-set "bypass" "no") (record "asset@2" "name" (record-get old "name"))))
		(preview-migration (record "asset@1" "name" "pump") "asset@2"))`)
	if err!=nil{t.Fatal(err)}
	if _,err=program.Evaluate(context.Background(),Snapshot{},LispLimits{MaxSteps:300,MaxDepth:64});!errors.Is(err,ErrLispMigrationEffect){t.Fatalf("migration effect error = %v",err)}
}


func TestLISPAISchemaCatalogPersistsAndRecoversWithEntity(t *testing.T) {
	ctx := context.Background()
	const root RootCID = "root:lispai-schema-catalog"
	store, err := OpenFileContentStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	journal := &contentTestJournal{}
	config := Config{
		Identity:Identity{RootCID:root,NodeID:"node:schema",PeerID:"peer:schema"},
		Authority:NewAuthority("owner",map[string][]string{"worker":{"write"}}),
		Authenticator:&testAuthenticator{},Persister:journal,Replicator:&testReplicator{},ContentStore:store,
	}
	entity, err := NewEntity(config)
	if err != nil { t.Fatal(err) }
	declaration, err := CompileLispAI(`(deftype "stock.item@1"
		(field "sku" string required (min-length 2))
		(field "quantity" integer required (min 0) (max 100)))`)
	if err != nil { t.Fatal(err) }
	plan, err := declaration.EvaluateWithContent(ctx,entity.Snapshot(),root,store,LispLimits{MaxSteps:200,MaxDepth:64})
	if err != nil { t.Fatal(err) }
	if plan.ContentManifest == nil || len(plan.Schemas)!=1 { t.Fatalf("schema declaration did not produce persisted catalog plan: %+v",plan) }
	if entity.Snapshot().Version != 0 { t.Fatal("schema evaluation mutated the entity before RequestTransition") }
	if _, err := entity.RequestTransition(ctx,TransitionRequest{ID:"schema-catalog-v1",ActorID:"worker",Capability:"write",ExpectedVersion:0,Operation:plan.Operation()}); err != nil { t.Fatal(err) }
	if entity.Snapshot().Version != 1 { t.Fatal("schema catalog transition was not committed") }

	validate, err := CompileLispAI(`(validate-record (record "stock.item@1" "sku" "P-10" "quantity" 9))`)
	if err != nil { t.Fatal(err) }
	result, err := validate.EvaluateWithContent(ctx,entity.Snapshot(),root,store,LispLimits{MaxSteps:200,MaxDepth:64})
	if err != nil || result.Value != true { t.Fatalf("persisted schema validation = %#v, %v",result.Value,err) }

	recovered, err := RecoverEntity(ctx,config,journal)
	if err != nil { t.Fatal(err) }
	result, err = validate.EvaluateWithContent(ctx,recovered.Snapshot(),root,store,LispLimits{MaxSteps:200,MaxDepth:64})
	if err != nil || result.Value != true { t.Fatalf("recovered schema validation = %#v, %v",result.Value,err) }
}

func TestLISPAIContentMigrationIsProposedThenGovernedAndRecoverable(t *testing.T) {
	ctx := context.Background()
	const root RootCID = "root:lispai-content-migration"
	store, err := OpenFileContentStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	journal := &contentTestJournal{}
	config := Config{
		Identity:Identity{RootCID:root,NodeID:"node:migration",PeerID:"peer:migration"},
		Authority:NewAuthority("owner",map[string][]string{"worker":{"write"}}),
		Authenticator:&testAuthenticator{},Persister:journal,Replicator:&testReplicator{},ContentStore:store,
	}
	entity, err := NewEntity(config)
	if err != nil { t.Fatal(err) }
	recordBytes := []byte(`{"$type":"inventory.item@1","fields":{"count":7,"sku":"A-1"}}`)
	recordEntry, err := StoreContentEntry(ctx,store,"records/item.json","application/json",recordBytes)
	if err != nil { t.Fatal(err) }
	migrationSource := `(begin
		(deftype "inventory.item@1"
			(field "sku" string required)
			(field "count" integer required (min 0)))
		(deftype "inventory.item@2"
			(field "sku" string required)
			(field "quantity" integer required (min 0))
			(field "state" string required (one-of "available" "held")))
		(defmigration "inventory.item@1" "inventory.item@2" (old)
			(record "inventory.item@2"
				"sku" (record-get old "sku")
				"quantity" (record-get old "count")
				"state" "available")))`
	migrationEntry, err := StoreContentEntry(ctx,store,"migrations/inventory-v1-v2.lisp","text/plain",[]byte(migrationSource))
	if err != nil { t.Fatal(err) }
	initialManifest, err := NewContentManifest(root,1,[]ContentEntry{recordEntry,migrationEntry})
	if err != nil { t.Fatal(err) }
	if _, err := entity.RequestTransition(ctx,TransitionRequest{ID:"seed-migration-fixtures",ActorID:"worker",Capability:"write",ExpectedVersion:0,Operation:ContentManifestTransition{Manifest:initialManifest}}); err != nil { t.Fatal(err) }

	program, err := CompileLispAI(`(begin
		(load-content "migrations/inventory-v1-v2.lisp")
		(migrate-content "records/item.json" "inventory.item@2"))`)
	if err != nil { t.Fatal(err) }
	plan, err := program.EvaluateWithContent(ctx,entity.Snapshot(),root,store,LispLimits{MaxSteps:1000,MaxDepth:96,MaxCallDepth:32})
	if err != nil { t.Fatal(err) }
	if plan.ContentManifest == nil || len(plan.Schemas)!=2 { t.Fatalf("migration plan lacks schema/content manifest: %+v",plan) }
	if entity.Snapshot().Version != 1 { t.Fatal("migration preview changed entity before governed transition") }
	current, err := loadVerifiedContentManifest(ctx,store,root,1,entity.Snapshot().ContentManifestCID)
	if err != nil { t.Fatal(err) }
	for _, entry := range current.Entries {
		if entry.Path=="records/item.json" && entry.CID!=recordEntry.CID { t.Fatal("uncommitted migration replaced the committed record") }
	}
	if _, err := entity.RequestTransition(ctx,TransitionRequest{ID:"apply-inventory-v1-v2",ActorID:"worker",Capability:"write",ExpectedVersion:1,Operation:plan.Operation()}); err != nil { t.Fatal(err) }
	if entity.Snapshot().Version != 2 { t.Fatal("migration transition did not advance entity version") }

	validate, err := CompileLispAI(`(validate-record (from-json (content-get "records/item.json")))`)
	if err != nil { t.Fatal(err) }
	result, err := validate.EvaluateWithContent(ctx,entity.Snapshot(),root,store,LispLimits{MaxSteps:300,MaxDepth:64})
	if err != nil || result.Value != true { t.Fatalf("migrated record validation = %#v, %v",result.Value,err) }
	migrated, err := CompileLispAI(`(from-json (content-get "records/item.json"))`)
	if err != nil { t.Fatal(err) }
	result, err = migrated.EvaluateWithContent(ctx,entity.Snapshot(),root,store,LispLimits{MaxSteps:300,MaxDepth:64})
	if err != nil { t.Fatal(err) }
	record, ok := result.Value.(LispRecord)
	if !ok || record.Type!="inventory.item@2" || record.Fields["quantity"]!=int64(7) { t.Fatalf("migrated content = %#v",result.Value) }

	recovered, err := RecoverEntity(ctx,config,journal)
	if err != nil { t.Fatal(err) }
	result, err = validate.EvaluateWithContent(ctx,recovered.Snapshot(),root,store,LispLimits{MaxSteps:300,MaxDepth:64})
	if err != nil || result.Value != true { t.Fatalf("recovered migrated record validation = %#v, %v",result.Value,err) }
}

func TestLISPAIRejectsCorruptPersistedSchemaCatalog(t *testing.T) {
	ctx := context.Background()
	const root RootCID = "root:lispai-corrupt-schema"
	store, err := OpenFileContentStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	journal := &contentTestJournal{}
	entity, err := NewEntity(Config{
		Identity:Identity{RootCID:root,NodeID:"node:corrupt",PeerID:"peer:corrupt"},
		Authority:NewAuthority("owner",map[string][]string{"worker":{"write"}}),
		Authenticator:&testAuthenticator{},Persister:journal,Replicator:&testReplicator{},ContentStore:store,
	})
	if err != nil { t.Fatal(err) }
	entry, err := StoreContentEntry(ctx,store,schemaContentPath("stock.item@1"),lispSchemaMediaType,[]byte(`{"id":"stock.item@1","version":1,"fields":[],"fingerprint":"sha256:broken"}`))
	if err != nil { t.Fatal(err) }
	manifest, err := NewContentManifest(root,1,[]ContentEntry{entry})
	if err != nil { t.Fatal(err) }
	if _, err := entity.RequestTransition(ctx,TransitionRequest{ID:"inject-invalid-schema-catalog",ActorID:"worker",Capability:"write",ExpectedVersion:0,Operation:ContentManifestTransition{Manifest:manifest}}); err != nil { t.Fatal(err) }
	program, err := CompileLispAI(`(list 1 2 3)`)
	if err != nil { t.Fatal(err) }
	if _, err := program.EvaluateWithContent(ctx,entity.Snapshot(),root,store,LispLimits{MaxSteps:100,MaxDepth:32}); !errors.Is(err,ErrLispSchemaIntegrity) {
		t.Fatalf("corrupt schema catalog error = %v, want ErrLispSchemaIntegrity",err)
	}
}

func TestLISPAIReservedSchemaPathsCannotBeModifiedByContentProposals(t *testing.T) {
	ctx := context.Background()
	store, err := OpenFileContentStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	const root RootCID = "root:lispai-reserved-path"
	journal := &contentTestJournal{}
	entity, err := NewEntity(Config{
		Identity:Identity{RootCID:root,NodeID:"node:reserved",PeerID:"peer:reserved"},
		Authority:NewAuthority("owner",map[string][]string{"worker":{"write"}}),
		Authenticator:&testAuthenticator{},Persister:journal,Replicator:&testReplicator{},ContentStore:store,
	})
	if err != nil { t.Fatal(err) }
	for _, source := range []string{
		`(propose-content-set "__per/schemas/fake.json" "application/json" "{}")`,
		`(propose-content-delete "__per/schemas/fake.json")`,
	}{
		program, err := CompileLispAI(source); if err != nil { t.Fatal(err) }
		if _, err := program.EvaluateWithContent(ctx,entity.Snapshot(),root,store,LispLimits{MaxSteps:100,MaxDepth:32}); !errors.Is(err,ErrLispSchema) && !errors.Is(err,ErrLispEvaluation) {
			t.Fatalf("reserved path proposal error = %v",err)
		}
	}
}

func TestLISPAISchemaRequiresExplicitPresenceAndCompatibleConstraints(t *testing.T) {
	for _, source := range []string{
		`(deftype "sample@1" (field "name" string))`,
		`(deftype "sample@1" (field "name" string required optional))`,
		`(deftype "sample@1" (field "count" integer required (min 0) (min 1)))`,
		`(deftype "sample@1" (field "count" integer required (one-of "zero" "one")))`,
	}{
		program, err := CompileLispAI(source); if err != nil { t.Fatal(err) }
		if _, err := program.Evaluate(context.Background(),Snapshot{},LispLimits{MaxSteps:200,MaxDepth:64}); !errors.Is(err,ErrLispSchema) {
			t.Fatalf("invalid schema declaration error = %v",err)
		}
	}
}


func TestLISPAIRejectsNonSerializableAnyValuesAndCrossFamilyMigrations(t *testing.T) {
	program, err := CompileLispAI(`(begin
		(deftype "sample@1" (field "payload" any required))
		(validate-record (record "sample@1" "payload" (lambda (x) x))))`)
	if err != nil { t.Fatal(err) }
	if _, err := program.Evaluate(context.Background(),Snapshot{},LispLimits{MaxSteps:200,MaxDepth:64}); !errors.Is(err,ErrLispSchemaValidation) {
		t.Fatalf("non-serializable schema value error = %v",err)
	}
	program, err = CompileLispAI(`(begin
		(deftype "source.item@1" (field "name" string required))
		(deftype "target.item@2" (field "name" string required))
		(defmigration "source.item@1" "target.item@2" (old)
			(record "target.item@2" "name" (record-get old "name"))))`)
	if err != nil { t.Fatal(err) }
	if _, err := program.Evaluate(context.Background(),Snapshot{},LispLimits{MaxSteps:300,MaxDepth:64}); !errors.Is(err,ErrLispMigration) {
		t.Fatalf("cross-family migration error = %v",err)
	}
}


func TestLISPAITransitionEngineRejectsInvalidTypedJSONContent(t *testing.T) {
	ctx := context.Background()
	const root RootCID = "root:lispai-schema-enforced-at-transition"
	store, err := OpenFileContentStore(t.TempDir())
	if err != nil { t.Fatal(err) }
	journal := &contentTestJournal{}
	config := Config{
		Identity:Identity{RootCID:root,NodeID:"node:schema-enforced",PeerID:"peer:schema-enforced"},
		Authority:NewAuthority("owner",map[string][]string{"worker":{"write"}}),
		Authenticator:&testAuthenticator{},Persister:journal,Replicator:&testReplicator{},ContentStore:store,
	}
	entity, err := NewEntity(config)
	if err != nil { t.Fatal(err) }
	declaration, err := CompileLispAI(`(deftype "stock.item@1"
		(field "sku" string required)
		(field "quantity" integer required (min 0)))`)
	if err != nil { t.Fatal(err) }
	plan, err := declaration.EvaluateWithContent(ctx,entity.Snapshot(),root,store,LispLimits{MaxSteps:200,MaxDepth:64})
	if err != nil { t.Fatal(err) }
	if _, err := entity.RequestTransition(ctx,TransitionRequest{ID:"install-stock-schema",ActorID:"worker",Capability:"write",ExpectedVersion:0,Operation:plan.Operation()}); err != nil { t.Fatal(err) }

	invalidEntry, err := StoreContentEntry(ctx,store,"records/invalid.json","application/json",[]byte(`{"$type":"stock.item@1","fields":{"quantity":-1,"sku":"A-1"}}`))
	if err != nil { t.Fatal(err) }
	current, err := loadVerifiedContentManifest(ctx,store,root,1,entity.Snapshot().ContentManifestCID)
	if err != nil { t.Fatal(err) }
	entries := append([]ContentEntry(nil),current.Entries...)
	entries = append(entries,invalidEntry)
	manifest, err := NewContentManifest(root,2,entries)
	if err != nil { t.Fatal(err) }
	_, err = entity.RequestTransition(ctx,TransitionRequest{ID:"bypass-schema-validation",ActorID:"worker",Capability:"write",ExpectedVersion:1,Operation:ContentManifestTransition{Manifest:manifest}})
	if !errors.Is(err,ErrLispSchemaValidation) { t.Fatalf("invalid typed content transition error = %v",err) }
	if entity.Snapshot().Version!=1 || len(journal.records)!=2 { t.Fatal("invalid typed content was persisted or committed") }
}

func TestLISPAIValidatesNestedRecordsAgainstTheirOwnSchemas(t *testing.T) {
	program, err := CompileLispAI(`(begin
		(deftype "address@1" (field "city" string required))
		(deftype "person@1" (field "address" record required))
		(validate-record (record "person@1" "address" (record "address@1" "city" "Havana"))))`)
	if err != nil { t.Fatal(err) }
	result, err := program.Evaluate(context.Background(),Snapshot{},LispLimits{MaxSteps:300,MaxDepth:64})
	if err != nil || result.Value!=true { t.Fatalf("valid nested record = %#v, %v",result.Value,err) }

	invalid, err := CompileLispAI(`(begin
		(deftype "address@1" (field "city" string required))
		(deftype "person@1" (field "address" record required))
		(validate-record (record "person@1" "address" (record "address@1" "city" 42))))`)
	if err != nil { t.Fatal(err) }
	if _, err := invalid.Evaluate(context.Background(),Snapshot{},LispLimits{MaxSteps:300,MaxDepth:64}); !errors.Is(err,ErrLispSchemaValidation) {
		t.Fatalf("invalid nested record error = %v",err)
	}
}
