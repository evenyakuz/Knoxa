package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/evenyakuz/Knoxa/internal/delivery"
	"github.com/evenyakuz/Knoxa/internal/store"
	"github.com/jackc/pgx/v5"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type API struct {
	Store        store.Store
	Key          string
	AllowPrivate bool
	Log          *slog.Logger
	RequestRate  int
	RequestBurst int
}

func (a API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { write(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if a.Store.Pool == nil || a.Store.Pool.Ping(ctx) != nil {
			write(w, 503, map[string]string{"status": "unavailable"})
			return
		}
		write(w, 200, map[string]string{"status": "ready"})
	})
	mux.HandleFunc("GET /api/v1/metrics", a.metrics)
	mux.HandleFunc("GET /api/v1/metrics/prometheus", a.prometheus)
	mux.HandleFunc("POST /api/v1/endpoints", a.createEndpoint)
	mux.HandleFunc("POST /api/v1/endpoints/{id}/rotate-secret", a.rotateSecret)
	mux.HandleFunc("GET /api/v1/endpoints", a.endpoints)
	mux.HandleFunc("POST /api/v1/events", a.event)
	mux.HandleFunc("GET /api/v1/deliveries", a.deliveries)
	mux.HandleFunc("GET /api/v1/deliveries/{id}", a.getDelivery)
	mux.HandleFunc("POST /api/v1/deliveries/{id}/retry", a.retry)
	lim := newLimiter(a.RequestRate, a.RequestBurst)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !lim.allow(time.Now()) {
			w.Header().Set("Retry-After", "1")
			problem(w, 429, "rate_limited", "request rate exceeded")
			return
		}
		audit := r.Method == http.MethodPost || r.Method == http.MethodPatch || r.Method == http.MethodDelete || r.Method == http.MethodPut
		rec := &statusWriter{ResponseWriter: w, status: 200}
		w = rec
		defer func() {
			if audit && a.Log != nil {
				a.Log.Info("api mutation", "method", r.Method, "route", safeRoute(r.Pattern), "status", rec.status)
			}
		}()
		if strings.HasPrefix(r.URL.Path, "/api/") {
			authorization := r.Header.Get("Authorization")
			token := strings.TrimPrefix(authorization, "Bearer ")
			if !strings.HasPrefix(authorization, "Bearer ") || a.Key == "" || subtle.ConstantTimeCompare(hashToken(token), hashToken(a.Key)) != 1 {
				problem(w, 401, "unauthorized", "invalid credentials")
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}
func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func problem(w http.ResponseWriter, status int, code, msg string) {
	write(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}
func (a API) fail(w http.ResponseWriter, err error) {
	a.Log.Error("request failed", "error_type", fmt.Sprintf("%T", err))
	problem(w, 500, "internal_error", "internal server error")
}
func read(w http.ResponseWriter, r *http.Request, v any) ([]byte, bool) {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		problem(w, 413, "too_large", "request exceeds limit")
		return nil, false
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err = dec.Decode(v); err != nil {
		problem(w, 400, "invalid_request", "invalid JSON")
		return nil, false
	}
	if dec.Decode(&struct{}{}) != io.EOF {
		problem(w, 400, "invalid_request", "invalid JSON")
		return nil, false
	}
	return b, true
}
func (a API) createEndpoint(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL string `json:"url"`
	}
	if _, ok := read(w, r, &in); !ok {
		return
	}
	if err := delivery.ValidateURL(in.URL, a.AllowPrivate); err != nil {
		problem(w, 400, "invalid_url", err.Error())
		return
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		a.fail(w, err)
		return
	}
	e, err := a.Store.CreateEndpoint(r.Context(), in.URL, hex.EncodeToString(secret))
	if err != nil {
		a.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	write(w, 201, e)
}
func (a API) endpoints(w http.ResponseWriter, r *http.Request) {
	v, err := a.Store.ListEndpoints(r.Context())
	if err != nil {
		a.fail(w, err)
		return
	}
	write(w, 200, map[string]any{"items": v})
}
func (a API) event(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("Idempotency-Key")
	if len(key) < 1 || len(key) > 255 {
		problem(w, 400, "invalid_request", "Idempotency-Key must be 1–255 characters")
		return
	}
	var in struct {
		Type string          `json:"type"`
		Data json.RawMessage `json:"data"`
	}
	raw, ok := read(w, r, &in)
	if !ok {
		return
	}
	if len(in.Type) == 0 || len(in.Type) > 255 || len(in.Data) == 0 || string(in.Data) == "null" {
		problem(w, 400, "invalid_request", "type and data are required")
		return
	}
	id, err := a.Store.CreateEvent(r.Context(), key, in.Type, in.Data, raw)
	if errors.Is(err, store.ErrConflict) {
		problem(w, 409, "conflict", "idempotency key already used with a different body")
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	write(w, 202, map[string]string{"id": id})
}
func (a API) deliveries(w http.ResponseWriter, r *http.Request) {
	v, err := a.Store.ListDeliveries(r.Context())
	if err != nil {
		a.fail(w, err)
		return
	}
	write(w, 200, map[string]any{"items": v})
}
func (a API) getDelivery(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		problem(w, 400, "invalid_request", "invalid ID")
		return
	}
	d, attempts, err := a.Store.GetDelivery(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		problem(w, 404, "not_found", "delivery not found")
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	write(w, 200, map[string]any{"delivery": d, "attempts": attempts})
}
func (a API) retry(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		problem(w, 400, "invalid_request", "invalid ID")
		return
	}
	err := a.Store.Retry(r.Context(), id)
	if errors.Is(err, store.ErrConflict) {
		problem(w, 409, "conflict", "delivery is missing or not failed")
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	write(w, 202, map[string]string{"status": "pending"})
}

func (a API) metrics(w http.ResponseWriter, r *http.Request) {
	m, err := a.Store.Metrics(r.Context())
	if err != nil {
		a.fail(w, err)
		return
	}
	write(w, 200, m)
}

// prometheus exposes database aggregates; they are gauges because retention may decrease them.
func (a API) prometheus(w http.ResponseWriter, r *http.Request) {
	m, err := a.Store.Metrics(r.Context())
	if err != nil {
		a.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	fmt.Fprintf(w, "# TYPE knoxa_deliveries gauge\nknoxa_deliveries{status=\"pending\"} %d\nknoxa_deliveries{status=\"in_progress\"} %d\nknoxa_deliveries{status=\"succeeded\"} %d\nknoxa_deliveries{status=\"failed\"} %d\n# TYPE knoxa_oldest_due_seconds gauge\nknoxa_oldest_due_seconds %f\n# TYPE knoxa_attempts gauge\nknoxa_attempts %d\n# TYPE knoxa_failed_attempts gauge\nknoxa_failed_attempts %d\n# TYPE knoxa_retries gauge\nknoxa_retries %d\n# TYPE knoxa_average_attempt_duration_ms gauge\nknoxa_average_attempt_duration_ms %f\n", m.Pending, m.InProgress, m.Succeeded, m.Failed, m.OldestPendingSeconds, m.Attempts, m.FailedAttempts, m.Retries, m.AverageDurationMS)
}

func (a API) rotateSecret(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		problem(w, 400, "invalid_request", "invalid ID")
		return
	}
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		a.fail(w, err)
		return
	}
	value := hex.EncodeToString(bytes)
	until, err := a.Store.RotateSecret(r.Context(), id, value)
	if errors.Is(err, store.ErrConflict) {
		problem(w, 409, "conflict", "endpoint missing or rotation already active")
		return
	}
	if err != nil {
		a.fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	write(w, 201, map[string]any{"signing_secret": value, "previous_valid_until": until})
}

func hashToken(value string) []byte { h := sha256.Sum256([]byte(value)); return h[:] }

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) { w.status = code; w.ResponseWriter.WriteHeader(code) }
func safeRoute(pattern string) string {
	if pattern == "" {
		return "unmatched"
	}
	return pattern
}
