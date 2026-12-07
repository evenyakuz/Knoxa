package delivery

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var blocked = []netip.Prefix{netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("2001:db8::/32")}

func safeIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	if ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return false
	}
	for _, p := range blocked {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}
func ValidateURL(raw string, allowPrivate bool) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return errors.New("invalid URL")
	}
	if u.Scheme != "https" && !(allowPrivate && u.Scheme == "http") {
		return errors.New("HTTPS required")
	}
	if u.Port() != "" {
		p, err := strconv.Atoi(u.Port())
		if err != nil || p < 1 || p > 65535 {
			return errors.New("invalid port")
		}
	}
	return nil
}
func NewClient(allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{Proxy: nil, ForceAttemptHTTP2: true, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 10 * time.Second}
	transport.DialContext = checkedDial(allowPrivate, net.DefaultResolver.LookupNetIP, dialer.DialContext)
	return &http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func checkedDial(allowPrivate bool, lookup func(context.Context, string, string) ([]netip.Addr, error), dial func(context.Context, string, string) (net.Conn, error)) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := lookup(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, errors.New("no resolved addresses")
		}
		if !allowPrivate {
			for _, ip := range ips {
				if !safeIP(ip) {
					return nil, errors.New("destination address is prohibited")
				}
			}
		}
		var last error
		for _, ip := range ips {
			conn, err := dial(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
			last = err
		}
		return nil, last
	}
}
func Signature(secret, timestamp string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(timestamp + "."))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

// SignatureV2 authenticates delivery identifiers as well as timestamp and body.
func SignatureV2(secret, timestamp, eventID, deliveryID string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte("v2." + timestamp + "." + eventID + "." + deliveryID + "."))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}
func Send(ctx context.Context, client *http.Client, allowPrivate bool, target, secret, eventID, deliveryID string, body []byte, previousSecret string) (int, error) {
	if err := ValidateURL(target, allowPrivate); err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(string(body)))
	if err != nil {
		return 0, err
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Knoxa-Event-ID", eventID)
	req.Header.Set("X-Knoxa-Delivery-ID", deliveryID)
	req.Header.Set("X-Knoxa-Timestamp", ts)
	req.Header.Set("X-Knoxa-Signature", "sha256="+Signature(secret, ts, body))
	req.Header.Set("X-Knoxa-Signature-V2", "sha256="+SignatureV2(secret, ts, eventID, deliveryID, body))
	if previousSecret != "" {
		req.Header.Set("X-Knoxa-Signature", "sha256="+Signature(previousSecret, ts, body))
		req.Header.Set("X-Knoxa-Signature-Previous-V2", "sha256="+SignatureV2(previousSecret, ts, eventID, deliveryID, body))
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("delivery request failed")
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	return res.StatusCode, nil
}
