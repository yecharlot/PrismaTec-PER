package per

import (
    "context"
    "crypto/sha256"
    "encoding/json"
    "errors"
    "path/filepath"
    "testing"
)

type testCustodyProtocol struct { reject bool }

func (p *testCustodyProtocol) RequestAcceptance(_ context.Context, offer CustodyOffer) (CustodyAcceptance, error) {
    if p.reject { return CustodyAcceptance{}, errors.New("destination rejected custody") }
    data, _ := json.Marshal(offer)
    digest := sha256.Sum256(append(data, []byte("|destination-test-key")...))
    return CustodyAcceptance{Offer:offer, Proof:digest[:]}, nil
}

func (p *testCustodyProtocol) VerifyAcceptance(_ context.Context, offer CustodyOffer, acceptance CustodyAcceptance) error {
    if p.reject { return errors.New("destination trust unavailable") }
    data, _ := json.Marshal(offer)
    digest := sha256.Sum256(append(data, []byte("|destination-test-key")...))
    if acceptance.Offer != offer || string(acceptance.Proof) != string(digest[:]) {
        return errors.New("acceptance proof mismatch")
    }
    return nil
}

func custodyConfig(path string, protocol CustodyProtocol) (Config, *FileStore) {
    store, _ := OpenFileStore(path)
    config := Config{
        Identity:Identity{RootCID:"root:custody", NodeID:"node:origin", PeerID:"peer:origin-process"},
        Authority:NewAuthority("owner", map[string][]string{
            "owner":{CustodyTransferCapability},
            "worker":{"write"},
        }),
        Initial:map[string]string{"status":"active"},
        Authenticator:&testAuthenticator{}, Persister:store, Replicator:&testReplicator{},
        CustodyProtocol:protocol,
    }
    return config, store
}

func TestCustodyTransferRequiresExplicitOwnerGrantAndDestinationAcceptance(t *testing.T) {
    ctx := context.Background()
    path := filepath.Join(t.TempDir(), "custody.journal")
    protocol := &testCustodyProtocol{}
    config, store := custodyConfig(path, protocol)
    defer store.Close()
    entity, err := NewEntity(config)
    if err != nil { t.Fatal(err) }

    denied := TransitionRequest{
        ID:"worker-takeover", ActorID:"worker", Capability:CustodyTransferCapability,
        ExpectedVersion:0, Operation:TransferCustody{ToNodeID:"node:destination"},
    }
    if _, err := entity.RequestTransition(ctx, denied); !errors.Is(err, ErrUnauthorized) {
        t.Fatalf("worker custody transfer = %v, want ErrUnauthorized", err)
    }
    rejectedProtocol := &testCustodyProtocol{reject:true}
    entity.custodyProtocol = rejectedProtocol
    request := TransitionRequest{
        ID:"destination-refusal", ActorID:"owner", Capability:CustodyTransferCapability,
        ExpectedVersion:0, Operation:TransferCustody{ToNodeID:"node:destination"},
    }
    if _, err := entity.RequestTransition(ctx, request); err == nil {
        t.Fatal("destination refusal was accepted")
    }
    if entity.Identity().NodeID != "node:origin" || entity.Snapshot().Version != 0 || len(storeRecords(t, store)) != 1 {
        t.Fatal("rejected transfer changed custody, version, or durable history")
    }
}

func TestCustodyTransferChangesNodeAndRecoversUnderNewCustodian(t *testing.T) {
    ctx := context.Background()
    path := filepath.Join(t.TempDir(), "custody.journal")
    protocol := &testCustodyProtocol{}
    config, store := custodyConfig(path, protocol)
    entity, err := NewEntity(config)
    if err != nil { t.Fatal(err) }

    evidence, err := entity.RequestTransition(ctx, TransitionRequest{
        ID:"custody-origin-to-destination", ActorID:"owner", Capability:CustodyTransferCapability,
        ExpectedVersion:0, Operation:TransferCustody{ToNodeID:"node:destination"},
    })
    if err != nil { t.Fatalf("transfer custody: %v", err) }
    if evidence.Custody == nil || evidence.Custody.Offer.FromNodeID != "node:origin" ||
        evidence.Custody.Offer.ToNodeID != "node:destination" {
        t.Fatalf("custody evidence does not bind both custodians: %#v", evidence.Custody)
    }
    if got := entity.Identity().NodeID; got != "node:destination" {
        t.Fatalf("current NodeID = %q, want destination", got)
    }
    if got := entity.Identity().RootCID; got != "root:custody" {
        t.Fatalf("RootCID changed during custody transfer: %q", got)
    }
    if _, err := entity.RequestTransition(ctx, TransitionRequest{ID:"source-must-stop", ActorID:"owner", Capability:CustodyTransferCapability, ExpectedVersion:1, Operation:TransferCustody{ToNodeID:"node:third"}}); !errors.Is(err, ErrCustodyRelinquished) {
        t.Fatalf("source process after transfer = %v, want ErrCustodyRelinquished", err)
    }
    if err := store.Close(); err != nil { t.Fatal(err) }

    recoveredStore, err := OpenFileStore(path)
    if err != nil { t.Fatal(err) }
    defer recoveredStore.Close()
    config.Identity.NodeID = "node:destination"
    config.Identity.PeerID = "peer:destination-process"
    config.Persister, config.Replicator = recoveredStore, &testReplicator{}
    recovered, err := RecoverEntity(ctx, config, recoveredStore)
    if err != nil { t.Fatalf("recover under new custodian: %v", err) }
    if got := recovered.Identity(); got.NodeID != "node:destination" ||
        got.RootCID != "root:custody" || got.PeerID != "peer:destination-process" {
        t.Fatalf("recovered identity = %+v", got)
    }
    if recovered.Snapshot().Version != 1 { t.Fatalf("recovered version = %d, want 1", recovered.Snapshot().Version) }

    if _, err := recovered.RequestTransition(ctx, TransitionRequest{
        ID:"destination-continues", ActorID:"worker", Capability:"write",
        ExpectedVersion:1, Operation:setValue("status","continued"),
    }); err != nil { t.Fatalf("new custodian could not continue entity: %v", err) }
    if got := recovered.Snapshot(); got.Version != 2 {
        t.Fatalf("continued version = %d, want 2", got.Version)
    }
}

func TestRecoveryRejectsTamperedCustodyAcceptance(t *testing.T) {
    ctx := context.Background()
    path := filepath.Join(t.TempDir(), "custody-tampered.journal")
    protocol := &testCustodyProtocol{}
    config, store := custodyConfig(path, protocol)
    entity, err := NewEntity(config)
    if err != nil { t.Fatal(err) }
    if _, err := entity.RequestTransition(ctx, TransitionRequest{
        ID:"custody-tamper", ActorID:"owner", Capability:CustodyTransferCapability,
        ExpectedVersion:0, Operation:TransferCustody{ToNodeID:"node:destination"},
    }); err != nil { t.Fatal(err) }
    records := storeRecords(t, store)
    if err := store.Close(); err != nil { t.Fatal(err) }
    records[1].Evidence.Custody.Proof[0] ^= 0xff
    reader := recordReaderFunc(func(context.Context, RootCID) ([]Record,error) { return records,nil })
    config.Identity.NodeID = "node:destination"
    if _, err := RecoverEntity(ctx, config, reader); !errors.Is(err, ErrInvalidJournal) {
        t.Fatalf("tampered custody recovery = %v, want ErrInvalidJournal", err)
    }
}

func TestRecoveryCannotSkipCustodyTransferOrClaimWrongNode(t *testing.T) {
    ctx := context.Background()
    path := filepath.Join(t.TempDir(), "custody-identity.journal")
    config, store := custodyConfig(path, &testCustodyProtocol{})
    defer store.Close()
    if _, err := NewEntity(config); err != nil { t.Fatal(err) }
    config.Identity.NodeID = "node:attacker"
    if _, err := RecoverEntity(ctx, config, store); !errors.Is(err, ErrIdentityMismatch) {
        t.Fatalf("recovery under unrelated NodeID = %v, want ErrIdentityMismatch", err)
    }
}

func storeRecords(t *testing.T, store *FileStore) []Record {
    t.Helper()
    records, err := store.Load(context.Background(), "root:custody")
    if err != nil { t.Fatal(err) }
    return records
}

// The deterministic test adapter models a trusted local process; production adapters
// must bind this check to actual private-key possession.
func (p *testCustodyProtocol) VerifyLocalCustodian(NodeID) error { return nil }
