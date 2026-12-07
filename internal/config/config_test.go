package config

import "testing"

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
