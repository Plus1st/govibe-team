package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/0xtonytr/gopro/internal/server/api"
	"github.com/0xtonytr/gopro/internal/shared"
)

func main() {
	cfg := shared.DefaultServerConfig()
	if err := cfg.Validate(); err != nil {
		log.Fatalf("invalid server config: %v", err)
	}

	app, err := api.NewApp(cfg)
	if err != nil {
		log.Fatalf("create app: %v", err)
	}
	defer func() {
		if err := app.Close(); err != nil {
			log.Printf("app close: %v", err)
		}
	}()
	server := &http.Server{
		Addr:    cfg.HTTPAddress,
		Handler: app.Handler(),
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("gopro server listening on %s", cfg.HTTPAddress)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server exited with error: %v", err)
		}
	}()

	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("server shutdown failed: %v", err)
	}
}
