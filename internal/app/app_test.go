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
