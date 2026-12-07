package delivery

import (
	"context"
	"crypto/hmac"
	"encoding/hex"
	"errors"
	"io"
	"net"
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
		if r.Header.Get("X-Knoxa-Signature-V2") != "sha256="+SignatureV2("secret", r.Header.Get("X-Knoxa-Timestamp"), "event", "delivery", body) {
			t.Error("invalid v2 signature")
		}
		if !hmac.Equal(a, b) || r.Header.Get("X-Knoxa-Delivery-ID") != "delivery" {
			t.Error("invalid signature or delivery ID")
		}
		w.WriteHeader(302)
	}))
	defer server.Close()
	code, err := Send(context.Background(), NewClient(true), true, server.URL, "secret", "event", "delivery", []byte(`{"x":1}`), "")
	if err != nil || code != 302 || !called {
		t.Fatalf("code=%d err=%v called=%v", code, err, called)
	}
	if _, err = Send(context.Background(), NewClient(false), false, server.URL, "secret", "event", "delivery", nil, ""); err == nil {
		t.Fatal("unsafe URL accepted")
	}
}

func TestSignatureVector(t *testing.T) {
	got := Signature("secret", "1700000000", []byte(`{"x":1}`))
	if got != "f3261f8b42908c182e5fb01269345543392417596f1d288447fde4ccbb4d6698" {
		t.Fatalf("signature = %s", got)
	}
}
func TestHTTPSPrivateAddressRejected(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("private server reached") }))
	defer server.Close()
	if _, err := Send(context.Background(), NewClient(false), false, server.URL, "secret", "event", "delivery", nil, ""); err == nil {
		t.Fatal("private HTTPS destination accepted")
	}
}

func TestSignatureV2BindsIdentifiers(t *testing.T) {
	a := SignatureV2("secret", "1700000000", "event", "delivery", []byte(`{"x":1}`))
	if a == SignatureV2("secret", "1700000000", "other", "delivery", []byte(`{"x":1}`)) || a == SignatureV2("secret", "1700000000", "event", "other", []byte(`{"x":1}`)) {
		t.Fatal("signature must bind event and delivery IDs")
	}
}

func TestRotationSignatures(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		ts := r.Header.Get("X-Knoxa-Timestamp")
		if r.Header.Get("X-Knoxa-Signature-V2") != "sha256="+SignatureV2("new", ts, "event", "delivery", body) {
			t.Error("new signature invalid")
		}
		if r.Header.Get("X-Knoxa-Signature-Previous-V2") != "sha256="+SignatureV2("old", ts, "event", "delivery", body) {
			t.Error("previous signature invalid")
		}
		if r.Header.Get("X-Knoxa-Signature") != "sha256="+Signature("old", ts, body) {
			t.Error("legacy signature must use previous key")
		}
	}))
	defer server.Close()
	if _, err := Send(context.Background(), NewClient(true), true, server.URL, "new", "event", "delivery", []byte(`{}`), "old"); err != nil {
		t.Fatal(err)
	}
}

func TestCheckedDialRejectsMixedDNSAndPinsIP(t *testing.T) {
	ctx := context.Background()
	called := false
	dial := func(_ context.Context, _, address string) (net.Conn, error) {
		called = true
		if address != "8.8.8.8:443" {
			t.Errorf("dialled unchecked address %s", address)
		}
		return nil, errors.New("test dial")
	}
	lookup := func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("127.0.0.1")}, nil
	}
	if _, err := checkedDial(false, lookup, dial)(ctx, "tcp", "example.test:443"); err == nil || called {
		t.Fatal("mixed DNS answers must be blocked before dialing")
	}
	lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	}
	_, _ = checkedDial(false, lookup, dial)(ctx, "tcp", "example.test:443")
	if !called {
		t.Fatal("expected dial to checked IP")
	}
	if safeIP(netip.MustParseAddr("2002:7f00:1::")) {
		t.Fatal("6to4 address accepted")
	}
}
