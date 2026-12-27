// Command hoppa-server runs the Hoppa central server.
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"hoppa-admin/libs/proto"
	"hoppa-admin/server/core"
)

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)
	log.Printf("Hoppa server %s starting", proto.Version)

	cfg, err := core.LoadConfig()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv, err := core.New(ctx, cfg)
	if err != nil {
		log.Fatalf("startup: %v", err)
	}
	if err := srv.Run(ctx); err != nil {
		log.Fatalf("server: %v", err)
	}
	log.Printf("stopped")
}
