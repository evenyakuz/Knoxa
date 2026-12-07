package config

import (
	"fmt"
	"net"
	"os"
	"time"
)

type Config struct {
	DatabaseURL     string
	HTTPAddr        string
	ShutdownTimeout time.Duration
	APIKey          string
	MasterKey       string
	Environment     string
	AllowPrivate    bool
}

func Load() (Config, error) {
	c := Config{DatabaseURL: os.Getenv("DATABASE_URL"), HTTPAddr: os.Getenv("HTTP_ADDR"), ShutdownTimeout: 10 * time.Second}
	c.APIKey = os.Getenv("API_KEY")
	c.MasterKey = os.Getenv("KNOXA_MASTER_KEY")
	c.Environment = os.Getenv("KNOXA_ENV")
	c.AllowPrivate = os.Getenv("ALLOW_PRIVATE_DESTINATIONS") == "true"
	if c.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	if c.HTTPAddr == "" {
		c.HTTPAddr = ":8080"
	}
	if _, _, err := net.SplitHostPort(c.HTTPAddr); err != nil {
		return Config{}, fmt.Errorf("invalid HTTP_ADDR: %w", err)
	}
	if value := os.Getenv("SHUTDOWN_TIMEOUT"); value != "" {
		d, err := time.ParseDuration(value)
		if err != nil || d <= 0 {
			return Config{}, fmt.Errorf("SHUTDOWN_TIMEOUT must be a positive duration")
		}
		c.ShutdownTimeout = d
	}
	return c, nil
}

// ValidateRuntimeSecurity prevents accidental use of demo settings in production.
func (c Config) ValidateRuntimeSecurity() error {
	if c.Environment != "" && c.Environment != "development" && c.Environment != "production" {
		return fmt.Errorf("KNOXA_ENV must be development or production")
	}
	if c.Environment == "production" {
		if c.AllowPrivate {
			return fmt.Errorf("private destinations are forbidden in production")
		}
		if c.MasterKey == "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=" {
			return fmt.Errorf("development encryption key is forbidden in production")
		}
		if c.APIKey == "local-development-key-change-me-123456" {
			return fmt.Errorf("development API key is forbidden in production")
		}
	}
	return nil
}
