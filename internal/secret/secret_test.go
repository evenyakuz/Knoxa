package secret

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestEncryptAndBindEndpoint(t *testing.T) {
	box, err := New(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	a, err := box.Encrypt("endpoint-a", "sensitive secret")
	if err != nil {
		t.Fatal(err)
	}
	b, err := box.Encrypt("endpoint-a", "sensitive secret")
	if err != nil {
		t.Fatal(err)
	}
	if a == b || strings.Contains(a, "sensitive secret") {
		t.Fatal("ciphertext reused nonce or leaked plaintext")
	}
	plain, err := box.Decrypt("endpoint-a", a)
	if err != nil || plain != "sensitive secret" {
		t.Fatal("roundtrip failed")
	}
	if _, err = box.Decrypt("endpoint-b", a); err == nil {
		t.Fatal("wrong endpoint accepted")
	}
	if _, err = box.Decrypt("endpoint-a", "plaintext"); err == nil {
		t.Fatal("plaintext accepted")
	}
	if _, err = New("bad"); err == nil {
		t.Fatal("bad key accepted")
	}
}
