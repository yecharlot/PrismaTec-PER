package per

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	libp2p "github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestEntitySyncEnforcesSignedCustodyGrantAndRevocation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	providerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer providerHost.Close()
	consumerHost, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"))
	if err != nil {
		t.Fatal(err)
	}
	defer consumerHost.Close()

	providerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer providerStore.Close()
	consumerStore, err := OpenIPFSStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer consumerStore.Close()

	const root RootCID = "root:signed-custody-sync"
	newCustodyTestEntity(t, ctx, providerStore, root, "signed-custody-genesis", "1", 1)
	providerSync, err := NewEntitySync(providerStore, providerHost, testContentRouting{})
	if err != nil {
		t.Fatal(err)
	}
	if err := providerSync.ProvideEntity(ctx, root); err != nil {
		t.Fatal(err)
	}

	authorityPublic, authorityPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := NewSignedCustodyAuthorizer(consumerStore, root, authorityPublic)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := SignCustodyStatement(authorityPrivate, root, 1, "", providerHost.ID(), CustodyGrant, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	grantHead, err := policy.Append(ctx, grant)
	if err != nil {
		t.Fatal(err)
	}

	routing := testContentRouting{providers: []peer.AddrInfo{{
		ID: providerHost.ID(), Addrs: providerHost.Addrs(),
	}}}
	consumerSync, err := NewEntitySyncWithCustodyAuthorizer(consumerStore, consumerHost, routing, policy)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := consumerSync.SyncEntity(ctx, root)
	if err != nil {
		t.Fatalf("signed grant did not authorize entity recovery: %v", err)
	}
	if manifest.RootCID != root || manifest.Version != 1 {
		t.Fatalf("unexpected recovered manifest: %+v", manifest)
	}

	revoke, err := SignCustodyStatement(authorityPrivate, root, 2, grantHead.HeadCID, providerHost.ID(), CustodyRevoke, time.Now().Add(time.Minute).UTC())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := policy.Append(ctx, revoke); err != nil {
		t.Fatal(err)
	}
	if _, err := consumerSync.SyncEntity(ctx, root); !errors.Is(err, ErrCustodyUnauthorized) {
		t.Fatalf("revoked provider synchronization error=%v, want ErrCustodyUnauthorized", err)
	}
	localManifest, err := consumerStore.EntityManifest(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	if localManifest.Version != 1 || localManifest.RootCID != root {
		t.Fatalf("revocation attempt damaged already recovered local history: %+v", localManifest)
	}
}
