package store

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/evenyakuz/Knoxa/internal/secret"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrConflict = errors.New("conflict")

type Store struct {
	Pool    *pgxpool.Pool
	Secrets *secret.Box
}
type Endpoint struct {
	ID        string    `json:"id"`
	URL       string    `json:"url"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	Secret    string    `json:"signing_secret,omitempty"`
}
type Delivery struct {
	ID            string    `json:"id"`
	EventID       string    `json:"event_id"`
	EndpointID    string    `json:"endpoint_id"`
	Status        string    `json:"status"`
	Attempts      int       `json:"attempts"`
	NextAttemptAt time.Time `json:"next_attempt_at"`
	CreatedAt     time.Time `json:"created_at"`
}
type Attempt struct {
	Attempt    int       `json:"attempt"`
	StatusCode *int      `json:"status_code"`
	Error      *string   `json:"error"`
	DurationMS int64     `json:"duration_ms"`
	CreatedAt  time.Time `json:"created_at"`
}
type Job struct {
	ID, EventID, EndpointID, Token, URL, Secret, Type string
	Data                                              json.RawMessage
	Attempt, CycleAttempt                             int
	PreviousSecret                                    *string
}

func (s Store) CreateEndpoint(ctx context.Context, url, signingSecret string) (Endpoint, error) {
	var e Endpoint
	if err := s.Pool.QueryRow(ctx, `SELECT gen_random_uuid()`).Scan(&e.ID); err != nil {
		return e, err
	}
	encrypted, err := s.Secrets.Encrypt(e.ID, signingSecret)
	if err != nil {
		return Endpoint{}, err
	}
	err = s.Pool.QueryRow(ctx, `INSERT INTO endpoints(id,url,secret) VALUES($1,$2,$3) RETURNING url,enabled,created_at`, e.ID, url, encrypted).Scan(&e.URL, &e.Enabled, &e.CreatedAt)
	if err == nil {
		e.Secret = signingSecret
	}
	return e, err
}
func (s Store) ListEndpoints(ctx context.Context) ([]Endpoint, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id,url,enabled,created_at FROM endpoints ORDER BY created_at,id LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Endpoint{}
	for rows.Next() {
		var e Endpoint
		if err := rows.Scan(&e.ID, &e.URL, &e.Enabled, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
func (s Store) CreateEvent(ctx context.Context, key, typ string, data json.RawMessage, raw []byte) (string, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, key); err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	var id string
	var old []byte
	err = tx.QueryRow(ctx, `SELECT event_id,request_hash FROM idempotency_keys WHERE key=$1 AND expires_at>now()`, key).Scan(&id, &old)
	if err == nil {
		if string(old) != string(sum[:]) {
			return "", ErrConflict
		}
		return id, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM idempotency_keys WHERE key=$1`, key); err != nil {
		return "", err
	}
	if err = tx.QueryRow(ctx, `INSERT INTO events(type,data) VALUES($1,$2) RETURNING id`, typ, []byte(data)).Scan(&id); err != nil {
		return "", err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO deliveries(event_id,endpoint_id) SELECT $1,id FROM endpoints WHERE enabled`, id); err != nil {
		return "", err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO idempotency_keys(key,request_hash,event_id,expires_at) VALUES($1,$2,$3,now()+interval '24 hours')`, key, sum[:], id); err != nil {
		return "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return "", err
	}
	return id, nil
}
func (s Store) ListDeliveries(ctx context.Context) ([]Delivery, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id,event_id,endpoint_id,status,attempts,next_attempt_at,created_at FROM deliveries ORDER BY created_at DESC,id DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Delivery{}
	for rows.Next() {
		var d Delivery
		if err := rows.Scan(&d.ID, &d.EventID, &d.EndpointID, &d.Status, &d.Attempts, &d.NextAttemptAt, &d.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
func (s Store) GetDelivery(ctx context.Context, id string) (Delivery, []Attempt, error) {
	var d Delivery
	err := s.Pool.QueryRow(ctx, `SELECT id,event_id,endpoint_id,status,attempts,next_attempt_at,created_at FROM deliveries WHERE id=$1`, id).Scan(&d.ID, &d.EventID, &d.EndpointID, &d.Status, &d.Attempts, &d.NextAttemptAt, &d.CreatedAt)
	if err != nil {
		return d, nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT attempt,status_code,error,duration_ms,created_at FROM delivery_attempts WHERE delivery_id=$1 ORDER BY attempt`, id)
	if err != nil {
		return d, nil, err
	}
	defer rows.Close()
	out := []Attempt{}
	for rows.Next() {
		var a Attempt
		if err := rows.Scan(&a.Attempt, &a.StatusCode, &a.Error, &a.DurationMS, &a.CreatedAt); err != nil {
			return d, nil, err
		}
		out = append(out, a)
	}
	return d, out, rows.Err()
}
func (s Store) Retry(ctx context.Context, id string) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE deliveries SET status='pending', retry_from=attempts, next_attempt_at=now() WHERE id=$1 AND status='failed'`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	return nil
}
func (s Store) Claim(ctx context.Context) (Job, error) {
	var j Job
	err := s.Pool.QueryRow(ctx, `WITH candidate AS (
 SELECT d.id FROM deliveries d JOIN endpoints ep ON ep.id=d.endpoint_id AND ep.enabled
 WHERE (d.status='pending' AND d.next_attempt_at<=now()) OR (d.status='in_progress' AND d.lease_until<now())
 ORDER BY d.next_attempt_at,d.id FOR UPDATE OF d SKIP LOCKED LIMIT 1
 ), claimed AS (UPDATE deliveries d SET status='in_progress',lease_token=gen_random_uuid(),lease_until=now()+interval '1 minute', attempts=attempts+1 FROM candidate c WHERE d.id=c.id RETURNING d.*)
 SELECT c.id,c.event_id,c.endpoint_id,c.lease_token,e.url,e.secret,ev.type,ev.data,c.attempts,c.attempts-c.retry_from,CASE WHEN e.previous_valid_until>now() THEN e.previous_secret ELSE NULL END FROM claimed c JOIN endpoints e ON e.id=c.endpoint_id JOIN events ev ON ev.id=c.event_id`).Scan(&j.ID, &j.EventID, &j.EndpointID, &j.Token, &j.URL, &j.Secret, &j.Type, &j.Data, &j.Attempt, &j.CycleAttempt, &j.PreviousSecret)
	return j, err
}
func (s Store) Complete(ctx context.Context, j Job, status string, code *int, description *string, duration time.Duration, delay time.Duration) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE deliveries SET status=$3,lease_token=NULL,lease_until=NULL,next_attempt_at=now()+($4 * interval '1 second') WHERE id=$1 AND lease_token=$2 AND status='in_progress'`, j.ID, j.Token, status, delay.Seconds())
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("stale claim: %w", ErrConflict)
	}
	_, err = tx.Exec(ctx, `INSERT INTO delivery_attempts(delivery_id,attempt,status_code,error,duration_ms) VALUES($1,$2,$3,$4,$5)`, j.ID, j.Attempt, code, description, duration.Milliseconds())
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

type Metrics struct {
	Pending              int64   `json:"pending"`
	OldestPendingSeconds float64 `json:"oldest_pending_seconds"`
	InProgress           int64   `json:"in_progress"`
	Succeeded            int64   `json:"succeeded"`
	Failed               int64   `json:"failed"`
	Attempts             int64   `json:"attempts"`
	FailedAttempts       int64   `json:"failed_attempts"`
	Retries              int64   `json:"retries"`
	AverageDurationMS    float64 `json:"average_duration_ms"`
}

func (s Store) Metrics(ctx context.Context) (Metrics, error) {
	var m Metrics
	err := s.Pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE status='pending'),count(*) FILTER(WHERE status='in_progress'),count(*) FILTER(WHERE status='succeeded'),count(*) FILTER(WHERE status='failed'), COALESCE(extract(epoch from now()-min(next_attempt_at) FILTER(WHERE status='pending' AND next_attempt_at<=now())),0) FROM deliveries`).Scan(&m.Pending, &m.InProgress, &m.Succeeded, &m.Failed, &m.OldestPendingSeconds)
	if err != nil {
		return m, err
	}
	err = s.Pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE status_code IS NULL OR status_code<200 OR status_code>=300),count(*) FILTER(WHERE attempt>1),COALESCE(avg(duration_ms),0) FROM delivery_attempts`).Scan(&m.Attempts, &m.FailedAttempts, &m.Retries, &m.AverageDurationMS)
	return m, err
}

// RotateSecret atomically swaps the encrypted secret and retains the prior one for the overlap.
func (s Store) RotateSecret(ctx context.Context, id, plaintext string) (time.Time, error) {
	encrypted, err := s.Secrets.Encrypt(id, plaintext)
	if err != nil {
		return time.Time{}, err
	}
	var expires time.Time
	err = s.Pool.QueryRow(ctx, `UPDATE endpoints SET previous_secret=secret,previous_valid_until=now()+interval '24 hours',secret=$2 WHERE id=$1 AND (previous_valid_until IS NULL OR previous_valid_until<=now()) RETURNING previous_valid_until`, id, encrypted).Scan(&expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, ErrConflict
	}
	return expires, err
}
func (s Store) PurgeExpiredSecrets(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, `UPDATE endpoints SET previous_secret=NULL,previous_valid_until=NULL WHERE previous_valid_until<=now()`)
	return err
}

// ValidateSecrets rejects plaintext and mismatched keys before serving requests or jobs.
func (s Store) ValidateSecrets(ctx context.Context) error {
	rows, err := s.Pool.Query(ctx, `SELECT id,secret,previous_secret FROM endpoints`)
	if err != nil {
		return fmt.Errorf("load endpoint secrets: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, value string
		var previous *string
		if err := rows.Scan(&id, &value, &previous); err != nil {
			return err
		}
		if _, err := s.Secrets.Decrypt(id, value); err != nil {
			return fmt.Errorf("endpoint secrets are not decryptable; run migration or check key")
		}
		if previous != nil {
			if _, err := s.Secrets.Decrypt(id, *previous); err != nil {
				return fmt.Errorf("previous endpoint secret is not decryptable; check key")
			}
		}
	}
	return rows.Err()
}
