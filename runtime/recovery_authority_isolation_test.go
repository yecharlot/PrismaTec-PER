package per

import (
	"context"
	"errors"
	"testing"
)

// Recovery may restore the last recorded custody/transport tuple, but it must
// never import the remote process's Authority or Authenticator. Those remain
// explicit local configuration at the receiving runtime boundary.
func TestRecoverEntityRestoresTransportIdentityWithoutImportingAuthority(t *testing.T) {
	ctx := context.Background()
	store := openIPFSStoreAt(t, t.TempDir())

	const root RootCID = "root:recovery-authority-isolation"
	sourceConfig := ipfsConfig(store)
	sourceConfig.Identity = Identity{
		RootCID: root,
		NodeID:  "node:remote-custodian",
		PeerID:  "peer:remote-transport",
	}
	sourceConfig.Authority = NewAuthority("remote-owner", nil)
	source, err := NewEntity(sourceConfig)
	if err != nil {
		t.Fatal(err)
	}
	_, err = source.RequestTransition(ctx, TransitionRequest{
		ID: "remote-authorized-transition", ActorID: "remote-owner",
		Capability: "write", ExpectedVersion: 0,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("recovered", "yes")
			return nil
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	localConfig := ipfsConfig(store)
	localConfig.Identity = Identity{
		RootCID: root,
		NodeID:  "node:local-process",
		PeerID:  "peer:local-transport",
	}
	localConfig.Authority = NewAuthority("local-owner", nil)
	recovered, err := RecoverEntity(ctx, localConfig)
	if err != nil {
		t.Fatal(err)
	}

	// RootCID continuity is preserved; the latest recorded transport/custody
	// tuple is visible, but it is not an authorization credential.
	gotIdentity := recovered.Identity()
	if gotIdentity.RootCID != root || gotIdentity.NodeID != "node:remote-custodian" ||
		gotIdentity.PeerID != "peer:remote-transport" {
		t.Fatalf("recovered identity=%+v; expected stable RootCID and recorded custody/transport tuple", gotIdentity)
	}

	_, err = recovered.RequestTransition(ctx, TransitionRequest{
		ID: "attempt-remote-owner", ActorID: "remote-owner",
		Capability: "write", ExpectedVersion: 1,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("unauthorized", "must-not-commit")
			return nil
		}),
	})
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("remote owner authorization error=%v, want ErrUnauthorized", err)
	}
	if recovered.Snapshot().Version != 1 {
		t.Fatalf("version changed after remote-owner attempt: %d", recovered.Snapshot().Version)
	}
	if _, exists := recovered.Snapshot().Value("unauthorized"); exists {
		t.Fatal("remote owner changed recovered state")
	}

	_, err = recovered.RequestTransition(ctx, TransitionRequest{
		ID: "local-owner-transition", ActorID: "local-owner",
		Capability: "write", ExpectedVersion: 1,
		Operation: testOperation(func(state *MutableState) error {
			state.Set("local-authority", "retained")
			return nil
		}),
	})
	if err != nil {
		t.Fatalf("locally configured owner could not continue recovered entity: %v", err)
	}
	if recovered.Snapshot().Version != 2 {
		t.Fatalf("version=%d after local authorized transition, want 2", recovered.Snapshot().Version)
	}
}
