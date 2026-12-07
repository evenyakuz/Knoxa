// encrypt-secrets migrates legacy plaintext endpoint secrets while all application processes are stopped.
package main

import (
	"context"
	"flag"
	"fmt"
	"github.com/evenyakuz/Knoxa/internal/config"
	"github.com/evenyakuz/Knoxa/internal/database"
	"github.com/evenyakuz/Knoxa/internal/secret"
	"log/slog"
	"os"
	"time"
)

func main() {
	if err := run(); err != nil {
		slog.Error("secret migration failed", "error", err)
		os.Exit(1)
	}
}
func run() error {
	execute := flag.Bool("execute", false, "write changes; default is dry run")
	flag.Parse()
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := cfg.ValidateRuntimeSecurity(); err != nil {
		return err
	}
	box, err := secret.New(cfg.MasterKey)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	pool, err := database.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `LOCK TABLE endpoints IN ACCESS EXCLUSIVE MODE`); err != nil {
		return fmt.Errorf("lock endpoints: %w", err)
	}
	rows, err := tx.Query(ctx, `SELECT id,secret,previous_secret FROM endpoints`)
	if err != nil {
		return err
	}
	type item struct{ id, encrypted string }
	var changes []item
	for rows.Next() {
		var id, value string
		var previous *string
		if err = rows.Scan(&id, &value, &previous); err != nil {
			rows.Close()
			return err
		}
		if previous != nil {
			if _, err = box.Decrypt(id, *previous); err != nil {
				rows.Close()
				return fmt.Errorf("previous secret cannot be verified with configured key")
			}
		}
		if secret.IsEncrypted(value) {
			if _, err = box.Decrypt(id, value); err != nil {
				rows.Close()
				return fmt.Errorf("encrypted secret cannot be verified with configured key")
			}
			continue
		}
		encrypted, e := box.Encrypt(id, value)
		if e != nil {
			rows.Close()
			return e
		}
		changes = append(changes, item{id, encrypted})
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if *execute {
		for _, entry := range changes {
			if _, err = tx.Exec(ctx, `UPDATE endpoints SET secret=$1 WHERE id=$2`, entry.encrypted, entry.id); err != nil {
				return err
			}
		}
		if err = tx.Commit(ctx); err != nil {
			return err
		}
	}
	slog.Info("secret migration", "plaintext_endpoints", len(changes), "dry_run", !*execute)
	return nil
}
