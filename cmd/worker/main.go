package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"math/big"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/evenyakuz/Knoxa/internal/config"
	"github.com/evenyakuz/Knoxa/internal/database"
	"github.com/evenyakuz/Knoxa/internal/delivery"
	"github.com/evenyakuz/Knoxa/internal/secret"
	"github.com/evenyakuz/Knoxa/internal/store"
	"github.com/jackc/pgx/v5"
)

func main() {
	if err := run(); err != nil {
		slog.Error("worker stopped", "error", err)
		os.Exit(1)
	}
}
func run() error {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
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
	s := store.Store{Pool: pool}
	client := delivery.NewClient(cfg.AllowPrivate)
	log.Info("worker started")
	nextSecretPurge := time.Time{}
	for ctx.Err() == nil {
		if time.Now().After(nextSecretPurge) {
			if err := s.PurgeExpiredSecrets(ctx); err != nil {
				log.Error("expired secret cleanup failed", "error", err)
			}
			nextSecretPurge = time.Now().Add(time.Minute)
		}
		j, err := s.Claim(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			log.Error("claim failed", "error", err)
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
			continue
		}
		signingSecret, err := box.Decrypt(j.EndpointID, j.Secret)
		if err != nil {
			log.Error("unable to decrypt endpoint secret", "delivery_id", j.ID)
			return err
		}
		previousSecret := ""
		if j.PreviousSecret != nil {
			previousSecret, err = box.Decrypt(j.EndpointID, *j.PreviousSecret)
			if err != nil {
				log.Error("unable to decrypt previous endpoint secret", "delivery_id", j.ID)
				return err
			}
		}
		body, err := json.Marshal(map[string]any{"id": j.EventID, "type": j.Type, "data": j.Data})
		if err != nil {
			log.Error("encode event failed", "error", err)
			continue
		}
		start := time.Now()
		code, sendErr := delivery.Send(ctx, client, cfg.AllowPrivate, j.URL, signingSecret, j.EventID, j.ID, body, previousSecret)
		duration := time.Since(start)
		if ctx.Err() != nil {
			break
		}
		status := "succeeded"
		var codePtr *int
		var msg *string
		if code != 0 {
			codePtr = &code
		}
		if sendErr != nil {
			text := "delivery request failed"
			msg = &text
		}
		if sendErr != nil || code < 200 || code >= 300 {
			status = "failed"
			if (sendErr != nil || code == 408 || code == 429 || code >= 500) && j.CycleAttempt < 5 {
				status = "pending"
			}
		}
		delay := time.Duration(1<<min(j.CycleAttempt, 6)) * time.Second
		n, _ := rand.Int(rand.Reader, big.NewInt(1000))
		if n != nil {
			delay += time.Duration(n.Int64()) * time.Millisecond
		}
		if err := s.Complete(ctx, j, status, codePtr, msg, duration, delay); err != nil {
			log.Error("record delivery failed", "delivery_id", j.ID, "error", err)
		}
	}
	log.Info("worker stopped")
	return nil
}
