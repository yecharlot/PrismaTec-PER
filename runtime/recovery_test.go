package per

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func openSQLiteAt(t *testing.T, path string) (*sql.DB, *SQLiteStore) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil { t.Fatal(err) }
	db.SetMaxOpenConns(1)
	store, err := NewSQLiteStore(context.Background(), db)
	if err != nil { db.Close(); t.Fatal(err) }
	return db, store
}

func sqliteConfig(store *SQLiteStore) Config {
	return Config{
		Identity: Identity{RootCID:"root:durable",NodeID:"node:a",PeerID:"peer:a"},
		Authority: NewAuthority("owner",nil),
		Initial: map[string]string{"counter":"0"},
		Authenticator: allowAllAuthenticator{},
		Persister: store, Outbox: store,
	}
}

func TestSQLiteAtomicCommitSurvivesRestartAndRecoversEntity(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "per.db")
	db, store := openSQLiteAt(t, path)
	entity, err := NewEntity(sqliteConfig(store))
	if err != nil { t.Fatal(err) }
	for i := uint64(0); i < 2; i++ {
		value := string(rune('1'+i))
		_, err := entity.RequestTransition(ctx, TransitionRequest{
			ID:"transition-"+value,ActorID:"owner",Capability:"write",ExpectedVersion:i,
			Operation:testOperation(func(s *MutableState) error { s.Set("counter",value); return nil }),
		})
		if err != nil { t.Fatal(err) }
	}
	if err := db.Close(); err != nil { t.Fatal(err) }

	reopened, durable := openSQLiteAt(t, path)
	defer reopened.Close()
	recovered, err := RecoverEntity(ctx, sqliteConfig(durable))
	if err != nil { t.Fatal(err) }
	if got := recovered.Snapshot().Version; got != 2 { t.Fatalf("recovered version=%d, want 2",got) }
	if got,_ := recovered.Snapshot().Value("counter"); got != "2" { t.Fatalf("recovered counter=%q, want 2",got) }
	if got := len(recovered.History()); got != 2 { t.Fatalf("recovered history=%d, want 2",got) }
	pending, err := durable.PendingCount(ctx)
	if err != nil || pending != 2 { t.Fatalf("pending=%d err=%v, want 2",pending,err) }

	publisher := &testReplicator{}
	dispatcher, err := NewOutboxDispatcher(durable, publisher)
	if err != nil { t.Fatal(err) }
	for expected := 1; expected <= 2; expected++ {
		delivered, err := dispatcher.DispatchBatch(ctx, "recovery-worker", 10, time.Minute)
		if err != nil || delivered != 1 { t.Fatalf("recovered dispatch %d: delivered=%d err=%v",expected,delivered,err) }
	}
	if got := len(publisher.snapshot()); got != 2 { t.Fatalf("published after restart=%d, want 2",got) }
	pending, err = durable.PendingCount(ctx)
	if err != nil || pending != 0 { t.Fatalf("pending after recovery dispatch=%d err=%v, want 0",pending,err) }
}

func TestSQLiteOutboxClaimAckAndFIFO(t *testing.T) {
	ctx := context.Background()
	db, store := openSQLiteAt(t, filepath.Join(t.TempDir(),"fifo.db"))
	defer db.Close()
	for _, seq := range []uint64{1,2} {
		record := Record{Identity:Identity{RootCID:"root:fifo"},Snapshot:Snapshot{Version:seq},Evidence:Evidence{Hash:string(rune('a'+seq))}}
		msg := OutboxMessage{ID:string(rune('a'+seq)),RootCID:"root:fifo",Sequence:seq,Record:record}
		if err:=store.PersistWithOutbox(ctx,record,msg); err!=nil { t.Fatal(err) }
	}
	first,err:=store.Claim(ctx,"worker-a",10,time.Minute)
	if err!=nil || len(first)!=1 || first[0].Sequence!=1 { t.Fatalf("first claim=%v err=%v",first,err) }
	second,err:=store.Claim(ctx,"worker-b",10,time.Minute)
	if err!=nil || len(second)!=0 { t.Fatalf("blocked FIFO claim=%v err=%v",second,err) }
	if err:=store.Ack(ctx,first[0].ID,"worker-a"); err!=nil { t.Fatal(err) }
	second,err=store.Claim(ctx,"worker-b",10,time.Minute)
	if err!=nil || len(second)!=1 || second[0].Sequence!=2 { t.Fatalf("second sequence claim=%v err=%v",second,err) }
	if err:=store.Ack(ctx,second[0].ID,"worker-b"); err!=nil { t.Fatal(err) }
}

func TestSQLiteRejectsExpiredOrForeignLease(t *testing.T) {
	ctx:=context.Background()
	db,store:=openSQLiteAt(t,filepath.Join(t.TempDir(),"lease.db"))
	defer db.Close()
	record:=Record{Identity:Identity{RootCID:"root:lease"},Snapshot:Snapshot{Version:1}}
	message:=OutboxMessage{ID:"lease-1",RootCID:"root:lease",Sequence:1,Record:record}
	if err:=store.PersistWithOutbox(ctx,record,message); err!=nil { t.Fatal(err) }
	claimed,err:=store.Claim(ctx,"worker-a",1,time.Nanosecond)
	if err!=nil || len(claimed)!=1 { t.Fatalf("claim=%v err=%v",claimed,err) }
	time.Sleep(time.Millisecond)
	if err:=store.Ack(ctx,"lease-1","worker-a"); !errors.Is(err,ErrOutboxLeaseLost) { t.Fatalf("expired Ack=%v",err) }
	if err:=store.Ack(ctx,"lease-1","worker-b"); !errors.Is(err,ErrOutboxLeaseLost) { t.Fatalf("foreign Ack=%v",err) }
}

func TestSQLiteAtomicInsertRollsBackRecordWhenOutboxInsertFails(t *testing.T) {
	ctx := context.Background()
	db, store := openSQLiteAt(t, filepath.Join(t.TempDir(), "atomic.db"))
	defer db.Close()
	first := Record{Identity:Identity{RootCID:"root:atomic"},Snapshot:Snapshot{Version:1},Evidence:Evidence{Hash:"hash-1"}}
	firstMessage := OutboxMessage{ID:"duplicate-message",RootCID:"root:atomic",Sequence:1,Record:first}
	if err := store.PersistWithOutbox(ctx,first,firstMessage); err != nil { t.Fatal(err) }

	second := Record{Identity:Identity{RootCID:"root:atomic"},Snapshot:Snapshot{Version:2},Evidence:Evidence{Hash:"hash-2"}}
	secondMessage := OutboxMessage{ID:"duplicate-message",RootCID:"root:atomic",Sequence:2,Record:second}
	if err := store.PersistWithOutbox(ctx,second,secondMessage); err == nil { t.Fatal("duplicate outbox ID unexpectedly committed") }
	records, err := store.LoadRecords(ctx,"root:atomic")
	if err != nil { t.Fatal(err) }
	if len(records) != 1 || records[0].Snapshot.Version != 1 {
		t.Fatalf("records after failed atomic commit=%v, want only version 1",records)
	}
}
