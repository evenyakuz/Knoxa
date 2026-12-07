package main

import (
	"context"
	"fmt"
	"github.com/evenyakuz/Knoxa/internal/app"
	"github.com/evenyakuz/Knoxa/internal/config"
	"github.com/evenyakuz/Knoxa/internal/database"
	"github.com/evenyakuz/Knoxa/internal/secret"
	"github.com/evenyakuz/Knoxa/internal/store"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	if err := run(); err != nil {
		slog.Error("api stopped", "error", err)
		os.Exit(1)
	}
}
func run() error {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if len(cfg.APIKey) < 32 {
		return fmt.Errorf("API_KEY must be at least 32 characters")
	}
	if err := cfg.ValidateRuntimeSecurity(); err != nil {
		return err
	}
	box, err := secret.New(cfg.MasterKey)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := database.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := (store.Store{Pool: pool, Secrets: box}).ValidateSecrets(ctx); err != nil {
		return err
	}
	return app.Serve(ctx, cfg.HTTPAddr, cfg.ShutdownTimeout, log, app.API{Store: store.Store{Pool: pool, Secrets: box}, Key: cfg.APIKey, AllowPrivate: cfg.AllowPrivate, Log: log, RequestRate: cfg.RequestRate, RequestBurst: cfg.RequestBurst}.Handler())
}
