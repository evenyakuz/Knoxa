package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/evenyakuz/Knoxa/internal/secret"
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
	rotation, err := os.ReadFile("../../migrations/00003_secret_rotation.sql")
	if err != nil {
		t.Fatal(err)
	}
	up += "\n" + strings.Split(string(rotation), "-- +goose Down")[0]
	if _, err = pool.Exec(ctx, up); err != nil {
		t.Fatal(err)
	}
	box, err := secret.New(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	return Store{Pool: pool, Secrets: box}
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

func TestPruneKeepsActiveAndRecent(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	if _, err := s.CreateEndpoint(ctx, "https://example.com", "secret"); err != nil {
		t.Fatal(err)
	}
	old, err := s.CreateEvent(ctx, "old", "test", json.RawMessage(`{}`), []byte("old"))
	if err != nil {
		t.Fatal(err)
	}
	active, err := s.CreateEvent(ctx, "active", "test", json.RawMessage(`{}`), []byte("active"))
	if err != nil {
		t.Fatal(err)
	}
	j, err := s.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if j.EventID != old {
		t.Fatalf("unexpected claimed event %s", j.EventID)
	}
	if err = s.Complete(ctx, j, "succeeded", nil, nil, time.Second, 0); err != nil {
		t.Fatal(err)
	}
	_, err = s.Pool.Exec(ctx, `UPDATE events SET created_at=now()-interval '40 days'; UPDATE idempotency_keys SET expires_at=now()-interval '1 day'; UPDATE delivery_attempts SET created_at=now()-interval '40 days'`)
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.Metrics(ctx)
	if err != nil || m.Pending != 1 || m.Succeeded != 1 || m.OldestPendingSeconds < 0 {
		t.Fatalf("metrics = %+v, error %v", m, err)
	}
	cutoff := time.Now().Add(-30 * 24 * time.Hour)
	n, err := s.Prune(ctx, cutoff, 100, true)
	if err != nil || n != 1 {
		t.Fatalf("dry run n=%d err=%v", n, err)
	}
	var count int
	if err = s.Pool.QueryRow(ctx, `SELECT count(*) FROM events`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("dry run deleted events: %d %v", count, err)
	}
	n, err = s.Prune(ctx, cutoff, 100, false)
	if err != nil || n != 1 {
		t.Fatalf("prune n=%d err=%v", n, err)
	}
	if err = s.Pool.QueryRow(ctx, `SELECT count(*) FROM events WHERE id=$1`, active).Scan(&count); err != nil || count != 1 {
		t.Fatalf("active event removed: %d %v", count, err)
	}
}

func TestEncryptedSecretsAndRotation(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	e, err := s.CreateEndpoint(ctx, "https://example.com", "old-secret")
	if err != nil {
		t.Fatal(err)
	}
	var stored string
	if err = s.Pool.QueryRow(ctx, `SELECT secret FROM endpoints WHERE id=$1`, e.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == "old-secret" || strings.Contains(stored, "old-secret") {
		t.Fatal("plaintext stored")
	}
	if err = s.ValidateSecrets(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RotateSecret(ctx, e.ID, "new-secret"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RotateSecret(ctx, e.ID, "another"); !errors.Is(err, ErrConflict) {
		t.Fatalf("overlapping rotation: %v", err)
	}
	_, err = s.CreateEvent(ctx, "rotation", "test", json.RawMessage(`{}`), []byte("rotation"))
	if err != nil {
		t.Fatal(err)
	}
	j, err := s.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if j.PreviousSecret == nil {
		t.Fatal("previous key missing")
	}
	old, err := s.Secrets.Decrypt(e.ID, *j.PreviousSecret)
	if err != nil || old != "old-secret" {
		t.Fatal("previous key incorrect")
	}
	current, err := s.Secrets.Decrypt(e.ID, j.Secret)
	if err != nil || current != "new-secret" {
		t.Fatal("current key incorrect")
	}
	if _, err = s.Pool.Exec(ctx, `UPDATE endpoints SET previous_valid_until=now()-interval '1 second' WHERE id=$1`, e.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.PurgeExpiredSecrets(ctx); err != nil {
		t.Fatal(err)
	}
	var previous *string
	if err = s.Pool.QueryRow(ctx, `SELECT previous_secret FROM endpoints WHERE id=$1`, e.ID).Scan(&previous); err != nil || previous != nil {
		t.Fatal("expired secret retained")
	}
}

func TestUntrustedStringsRemainData(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	payload := `x'); DROP TABLE endpoints; --`
	if _, err := s.CreateEndpoint(ctx, "https://example.com/"+payload, "secret"); err != nil {
		t.Fatal(err)
	}
	id, err := s.CreateEvent(ctx, payload, payload, json.RawMessage(`{"value":"'; DROP TABLE events; --"}`), []byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	var typ string
	if err = s.Pool.QueryRow(ctx, `SELECT type FROM events WHERE id=$1`, id).Scan(&typ); err != nil || typ != payload {
		t.Fatalf("type=%q error=%v", typ, err)
	}
	var count int
	if err = s.Pool.QueryRow(ctx, `SELECT count(*) FROM endpoints`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("endpoints count=%d error=%v", count, err)
	}
}
