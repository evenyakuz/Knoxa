package app

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLimiter(t *testing.T) {
	l := newLimiter(1, 2)
	now := time.Now()
	if !l.allow(now) || !l.allow(now) || l.allow(now) {
		t.Fatal("burst not enforced")
	}
	if !l.allow(now.Add(time.Second)) || l.allow(now.Add(time.Second)) {
		t.Fatal("refill not enforced")
	}
}

func TestHTTPRateLimit(t *testing.T) {
	handler := (API{RequestRate: 1, RequestBurst: 1}).Handler()
	first := httptest.NewRecorder()
	handler.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	second := httptest.NewRecorder()
	handler.ServeHTTP(second, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if first.Code != 200 || second.Code != 429 || second.Header().Get("Retry-After") != "1" {
		t.Fatalf("statuses %d %d", first.Code, second.Code)
	}
}
