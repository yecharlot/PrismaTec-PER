package per

import (
    "context"
    "errors"
    "path/filepath"
    "testing"
)

func TestAuthorityGrantAndRevokeAreGovernedTransitions(t *testing.T) {
    ctx := context.Background()
    path := filepath.Join(t.TempDir(), "authority.journal")
    store, err := OpenFileStore(path)
    if err != nil { t.Fatal(err) }
    config := Config{
        Identity:Identity{RootCID:"root:authority-lifecycle", NodeID:"node:authority", PeerID:"peer:first"},
        Authority:NewAuthority("owner", nil),
        Initial:map[string]string{"status":"ready"},
        Authenticator:&testAuthenticator{}, Persister:store, Replicator:&testReplicator{},
    }
    entity, err := NewEntity(config)
    if err != nil { t.Fatal(err) }

    grant := TransitionRequest{
        ID:"grant-worker-write", ActorID:"owner", Capability:AuthorityManageCapability,
        ExpectedVersion:0, Operation:GrantCapability{ActorID:"worker", Capability:"inventory.write"},
    }
    if _, err := entity.RequestTransition(ctx, grant); err != nil { t.Fatalf("grant transition: %v", err) }
    if got := entity.AuthoritySnapshot()["worker"]; len(got) != 1 || got[0] != "inventory.write" {
        t.Fatalf("authority after grant = %#v", got)
    }

    workerWrite := TransitionRequest{
        ID:"worker-write", ActorID:"worker", Capability:"inventory.write", ExpectedVersion:1,
        Operation:setValue("status","updated"),
    }
    if _, err := entity.RequestTransition(ctx, workerWrite); err != nil { t.Fatalf("granted worker transition: %v", err) }

    revoke := TransitionRequest{
        ID:"revoke-worker-write", ActorID:"owner", Capability:AuthorityManageCapability,
        ExpectedVersion:2, Operation:RevokeCapability{ActorID:"worker", Capability:"inventory.write"},
    }
    if _, err := entity.RequestTransition(ctx, revoke); err != nil { t.Fatalf("revoke transition: %v", err) }
    workerWrite.ID = "worker-write-after-revoke"
    workerWrite.ExpectedVersion = 3
    if _, err := entity.RequestTransition(ctx, workerWrite); !errors.Is(err, ErrUnauthorized) {
        t.Fatalf("worker after revocation = %v, want ErrUnauthorized", err)
    }
    if err := store.Close(); err != nil { t.Fatal(err) }

    // Recovery derives current authority from the journal, not from caller configuration.
    recoveredStore, err := OpenFileStore(path)
    if err != nil { t.Fatal(err) }
    defer recoveredStore.Close()
    config.Identity.PeerID = "peer:recovered"
    config.Authority = Authority{}
    config.Persister, config.Replicator = recoveredStore, &testReplicator{}
    recovered, err := RecoverEntity(ctx, config, recoveredStore)
    if err != nil { t.Fatalf("recover governed authority: %v", err) }
    if recovered.Snapshot().Version != 3 { t.Fatalf("recovered version = %d, want 3", recovered.Snapshot().Version) }
    if _, exists := recovered.AuthoritySnapshot()["worker"]; exists {
        t.Fatal("revoked worker grant reappeared after recovery")
    }
    workerWrite.ID = "worker-write-after-recovery"
    if _, err := recovered.RequestTransition(ctx, workerWrite); !errors.Is(err, ErrUnauthorized) {
        t.Fatalf("recovered revoked worker = %v, want ErrUnauthorized", err)
    }
}

func TestOnlyOwnerCanMutateAuthorityAndOwnerHasNoOperationalWildcard(t *testing.T) {
    fixture := newTestFixture(t, map[string]string{"value":"before"})
    request := TransitionRequest{
        ID:"non-owner-grant", ActorID:"worker", Capability:AuthorityManageCapability,
        ExpectedVersion:0, Operation:GrantCapability{ActorID:"worker", Capability:"admin"},
    }
    if _, err := fixture.entity.RequestTransition(context.Background(), request); !errors.Is(err, ErrUnauthorized) {
        t.Fatalf("non-owner authority mutation = %v, want ErrUnauthorized", err)
    }
    request.ID = "owner-no-operational-wildcard"
    request.ActorID = "owner"
    request.Capability = "unlisted.operation"
    request.Operation = setValue("value","after")
    if _, err := fixture.entity.RequestTransition(context.Background(), request); !errors.Is(err, ErrUnauthorized) {
        t.Fatalf("owner operational wildcard = %v, want ErrUnauthorized", err)
    }
    if fixture.entity.Snapshot().Version != 0 { t.Fatal("rejected authority request changed entity version") }
}


type invalidAuthorityMutation struct { changeOwner bool }
func (invalidAuthorityMutation) Apply(*MutableState) error { return nil }
func (m invalidAuthorityMutation) ApplyAuthority(current Authority) (Authority, error) {
    next := NewAuthority(current.OwnerID, nil)
    next.grants = cloneGrants(current.grants)
    if m.changeOwner {
        next.OwnerID = "attacker"
    } else {
        next.grants["worker"] = map[string]bool{"one":true, "two":true}
    }
    return next, nil
}

func TestAuthorityMutationCannotReplaceOwnerOrBatchGrants(t *testing.T) {
    for _, changeOwner := range []bool{true, false} {
        fixture := newTestFixture(t, nil)
        request := TransitionRequest{
            ID:"invalid-governance", ActorID:"owner", Capability:AuthorityManageCapability,
            ExpectedVersion:0, Operation:invalidAuthorityMutation{changeOwner:changeOwner},
        }
        if _, err := fixture.entity.RequestTransition(context.Background(), request); !errors.Is(err, ErrInvalidAuthorityMutation) {
            t.Fatalf("invalid authority mutation (changeOwner=%v) = %v, want ErrInvalidAuthorityMutation", changeOwner, err)
        }
        if fixture.entity.Snapshot().Version != 0 { t.Fatal("invalid authority mutation advanced entity version") }
    }
}
