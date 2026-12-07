package delivery

import (
	"context"
	"crypto/hmac"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestDestinationPolicy(t *testing.T) {
	for _, tc := range []struct {
		ip   string
		safe bool
	}{{"127.0.0.1", false}, {"10.0.0.1", false}, {"169.254.169.254", false}, {"100.64.0.1", false}, {"::1", false}, {"::ffff:127.0.0.1", false}, {"8.8.8.8", true}} {
		if got := safeIP(netip.MustParseAddr(tc.ip)); got != tc.safe {
			t.Errorf("%s: %v", tc.ip, got)
		}
	}
	if ValidateURL("http://example.com", false) == nil {
		t.Fatal("http must be rejected")
	}
}
func TestSignedDeliveryAndRedirect(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		body, _ := io.ReadAll(r.Body)
		got := strings.TrimPrefix(r.Header.Get("X-Knoxa-Signature"), "sha256=")
		expected := Signature("secret", r.Header.Get("X-Knoxa-Timestamp"), body)
		a, _ := hex.DecodeString(got)
		b, _ := hex.DecodeString(expected)
		if !hmac.Equal(a, b) || r.Header.Get("X-Knoxa-Delivery-ID") != "delivery" {
			t.Error("invalid signature or delivery ID")
		}
		w.WriteHeader(302)
	}))
	defer server.Close()
	code, err := Send(context.Background(), NewClient(true), true, server.URL, "secret", "event", "delivery", []byte(`{"x":1}`))
	if err != nil || code != 302 || !called {
		t.Fatalf("code=%d err=%v called=%v", code, err, called)
	}
	if _, err = Send(context.Background(), NewClient(false), false, server.URL, "secret", "event", "delivery", nil); err == nil {
		t.Fatal("unsafe URL accepted")
	}
}
