package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/yecharlot/PrismaTec-PER/arkea"
	arkeamcp "github.com/yecharlot/PrismaTec-PER/arkea/mcp"
	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

type configuredActorAuthenticator struct {
	actorID string
}

func (a configuredActorAuthenticator) Authenticate(_ context.Context, actorID string) error {
	if actorID == "" || actorID != a.actorID {
		return fmt.Errorf("arkea MCP: configured local actor identity mismatch")
	}
	return nil
}

func requiredEnv(name string) string {
	value := os.Getenv(name)
	if value == "" {
		log.Fatalf("%s is required; ARKEA MCP must be configured with a durable PER registry", name)
	}
	return value
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	storePath := requiredEnv("ARKEA_STORE_PATH")
	rootCID := per.RootCID(requiredEnv("ARKEA_ROOT_CID"))
	actorID := requiredEnv("ARKEA_ACTOR_ID")
	capability := os.Getenv("ARKEA_ACIP_CAPABILITY")
	if capability == "" {
		capability = "acip:append"
	}

	store, err := per.OpenIPFSStore(storePath)
	if err != nil {
		log.Fatalf("open PER datastore: %v", err)
	}
	defer func() {
		if err := store.Close(); err != nil {
			log.Printf("close PER datastore: %v", err)
		}
	}()

	config := per.Config{
		Identity:      per.Identity{RootCID: rootCID, NodeID: per.NodeID("arkea-local"), PeerID: per.PeerID("arkea-mcp-stdio")},
		Authority:     per.NewAuthority(actorID, nil),
		Initial:       map[string]string{},
		Authenticator: configuredActorAuthenticator{actorID: actorID},
		Persister:     store,
		Outbox:        store,
	}
	entity, err := per.RecoverEntity(ctx, config)
	if err != nil {
		log.Fatalf("recover ARKEA PER registry: %v", err)
	}
	protocol, err := arkea.NewPERCooperativeProtocol(entity, store, actorID, capability)
	if err != nil {
		log.Fatalf("configure persistent ACIP registry: %v", err)
	}

	// No assessor is installed by default. External models may submit and inspect
	// contributions, but evaluation fails closed until trusted local assessment
	// and evidence-verification code is supplied by the host application.
	server := arkeamcp.NewServerWithCooperation(protocol, nil)
	if err := server.Serve(ctx, os.Stdin, os.Stdout); err != nil && ctx.Err() == nil {
		log.Printf("ARKEA MCP stopped: %v", err)
		os.Exit(1)
	}
}
