package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testStore(t *testing.T) Store {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL for PostgreSQL integration tests")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("knoxa_test_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); admin.Close() })
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	migration, err := os.ReadFile("../../migrations/00002_delivery.sql")
	if err != nil {
		t.Fatal(err)
	}
	up := strings.Split(string(migration), "-- +goose Down")[0]
	if _, err = pool.Exec(ctx, up); err != nil {
		t.Fatal(err)
	}
	return Store{Pool: pool}
}
func TestEventIdempotencyAndLeases(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	_, err := s.CreateEndpoint(ctx, "https://example.com", "secret")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	ids := make(chan string, 8)
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, err := s.CreateEvent(ctx, "key", "test", json.RawMessage(`{"x":1}`), []byte(`same`))
			ids <- id
			errs <- err
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var first string
	for id := range ids {
		if first == "" {
			first = id
		}
		if id != first {
			t.Fatal("duplicate event")
		}
	}
	if _, err := s.CreateEvent(ctx, "key", "test", json.RawMessage(`{}`), []byte(`different`)); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflict = %v", err)
	}
	jobs := make(chan Job, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			j, err := s.Claim(ctx)
			if err == nil {
				jobs <- j
			} else if !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("claim: %v", err)
			}
		}()
	}
	wg.Wait()
	close(jobs)
	var original Job
	count := 0
	for j := range jobs {
		original = j
		count++
	}
	if count != 1 {
		t.Fatalf("claimed %d times", count)
	}
	if _, err := s.Pool.Exec(ctx, `UPDATE deliveries SET lease_until=now()-interval '1 second' WHERE id=$1`, original.ID); err != nil {
		t.Fatal(err)
	}
	recovered, err := s.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Token == original.Token {
		t.Fatal("lease token did not change")
	}
	if err = s.Complete(ctx, original, "succeeded", nil, nil, time.Second, 0); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale completion = %v", err)
	}
	if err = s.Complete(ctx, recovered, "failed", nil, nil, time.Second, 0); err != nil {
		t.Fatal(err)
	}
	if err = s.Retry(ctx, recovered.ID); err != nil {
		t.Fatal(err)
	}
	again, err := s.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if again.CycleAttempt != 1 {
		t.Fatalf("retry cycle attempt %d", again.CycleAttempt)
	}
	if err = s.Complete(ctx, again, "succeeded", nil, nil, time.Second, 0); err != nil {
		t.Fatal(err)
	}
	_, attempts, err := s.GetDelivery(ctx, recovered.ID)
	if err != nil || len(attempts) != 2 {
		t.Fatalf("attempt history %v: %v", attempts, err)
	}
}
