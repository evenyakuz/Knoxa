package app

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealth(t *testing.T) {
	for _, tt := range []struct {
		method string
		status int
	}{{http.MethodGet, 200}, {http.MethodPost, 405}} {
		t.Run(tt.method, func(t *testing.T) {
			w := httptest.NewRecorder()
			(API{}).Handler().ServeHTTP(w, httptest.NewRequest(tt.method, "/healthz", nil))
			if w.Code != tt.status {
				t.Fatalf("status = %d", w.Code)
			}
			if tt.status == 200 && strings.TrimSpace(w.Body.String()) != `{"status":"ok"}` {
				t.Fatalf("body = %q", w.Body.String())
			}
		})
	}
}

func TestAuthentication(t *testing.T) {
	api := API{Key: "example-key"}.Handler()
	for _, header := range []string{"", "example-key", "Bearer wrong"} {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/endpoints", nil)
		request.Header.Set("Authorization", header)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, request)
		if w.Code != 401 {
			t.Errorf("header %q got %d", header, w.Code)
		}
	}
}

func TestReadinessWithoutDatabase(t *testing.T) {
	w := httptest.NewRecorder()
	(API{}).Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", w.Code)
	}
}

func TestAuditDoesNotLogSecretsOrURLs(t *testing.T) {
	var output bytes.Buffer
	api := API{Key: "test-key", Log: slog.New(slog.NewJSONHandler(&output, nil))}.Handler()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/events?secret=hidden", strings.NewReader(`{"secret":"hidden-body"}`))
	r.Header.Set("Authorization", "Bearer hidden-token")
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	log := output.String()
	for _, value := range []string{"hidden-token", "hidden-body", "hidden"} {
		if strings.Contains(log, value) {
			t.Fatalf("sensitive value in log: %s", log)
		}
	}
	if !strings.Contains(log, "api mutation") || w.Code != 401 {
		t.Fatal("missing audit event")
	}
}
