package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/test")
	t.Setenv("HTTP_ADDR", "")
	t.Setenv("SHUTDOWN_TIMEOUT", "")
	c, err := Load()
	if err != nil || c.HTTPAddr != ":8080" {
		t.Fatalf("config=%+v err=%v", c, err)
	}
	t.Setenv("SHUTDOWN_TIMEOUT", "-1s")
	if _, err := Load(); err == nil {
		t.Fatal("expected invalid timeout")
	}
	t.Setenv("DATABASE_URL", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected missing database")
	}
}

func TestProductionRejectsInsecureSettings(t *testing.T) {
	c := Config{Environment: "production", DatabaseURL: "postgres://db/knoxa?sslmode=disable", MasterKey: "some-key"}
	if c.ValidateRuntimeSecurity() == nil {
		t.Fatal("database TLS not enforced")
	}
	c.DatabaseURL = "postgres://db/knoxa?sslmode=verify-full"
	c.AllowPrivate = true
	if c.ValidateRuntimeSecurity() == nil {
		t.Fatal("private bypass accepted")
	}
	c.AllowPrivate = false
	c.MasterKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	if c.ValidateRuntimeSecurity() == nil {
		t.Fatal("demo key accepted")
	}
}
func TestSecretFiles(t *testing.T) {
	p := filepath.Join(t.TempDir(), "api-key")
	if err := os.WriteFile(p, []byte("file-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("API_KEY", "")
	t.Setenv("API_KEY_FILE", p)
	value, err := readSecret("API_KEY")
	if err != nil || value != "file-secret" {
		t.Fatal("file secret not loaded")
	}
	t.Setenv("API_KEY", "also-set")
	if _, err = readSecret("API_KEY"); err == nil {
		t.Fatal("ambiguous secret accepted")
	}
}
