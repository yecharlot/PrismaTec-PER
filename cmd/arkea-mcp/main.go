package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	arkeamcp "github.com/yecharlot/PrismaTec-PER/arkea/mcp"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := arkeamcp.NewServer().Serve(ctx, os.Stdin, os.Stdout); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
