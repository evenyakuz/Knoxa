package main

import (
	"context"
	"flag"
	"fmt"
	"github.com/evenyakuz/Knoxa/internal/config"
	"github.com/evenyakuz/Knoxa/internal/database"
	"github.com/evenyakuz/Knoxa/internal/store"
	"log/slog"
	"os"
	"time"
)

func main() {
	if err := run(); err != nil {
		slog.Error("retention failed", "error", err)
		os.Exit(1)
	}
}
func run() error {
	days := flag.Int("days", 30, "retain records at least this many days")
	limit := flag.Int("limit", 100, "maximum events per run (1–1000)")
	execute := flag.Bool("execute", false, "actually delete; default is dry run")
	flag.Parse()
	if *days < 1 || *days > 36500 {
		return fmt.Errorf("days must be between 1 and 36500")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := cfg.ValidateRuntimeSecurity(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	pool, err := database.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	n, err := (store.Store{Pool: pool}).Prune(ctx, time.Now().Add(-time.Duration(*days)*24*time.Hour), *limit, !*execute)
	if err != nil {
		return err
	}
	slog.Info("retention batch", "eligible_events", n, "dry_run", !*execute)
	return nil
}
