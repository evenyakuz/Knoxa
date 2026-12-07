package app

import (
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
