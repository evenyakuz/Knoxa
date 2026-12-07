package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	DatabaseURL     string
	HTTPAddr        string
	ShutdownTimeout time.Duration
	APIKey          string
	MasterKey       string
	Environment     string
	RequestRate     int
	RequestBurst    int
	AllowPrivate    bool
}

func Load() (Config, error) {
	c := Config{HTTPAddr: os.Getenv("HTTP_ADDR"), ShutdownTimeout: 10 * time.Second}
	var err error
	c.DatabaseURL, err = readSecret("DATABASE_URL")
	if err != nil {
		return Config{}, err
	}
	c.APIKey, err = readSecret("API_KEY")
	if err != nil {
		return Config{}, err
	}
	c.MasterKey, err = readSecret("KNOXA_MASTER_KEY")
	if err != nil {
		return Config{}, err
	}
	c.Environment = os.Getenv("KNOXA_ENV")
	c.RequestRate = 50
	c.RequestBurst = 100
	for _, item := range []struct {
		name  string
		value *int
	}{{"MAX_REQUESTS_PER_SECOND", &c.RequestRate}, {"MAX_REQUEST_BURST", &c.RequestBurst}} {
		if raw := os.Getenv(item.name); raw != "" {
			n, e := strconv.Atoi(raw)
			if e != nil || n < 1 || n > 100000 {
				return Config{}, fmt.Errorf("%s must be between 1 and 100000", item.name)
			}
			*item.value = n
		}
	}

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
		dsn, err := url.Parse(c.DatabaseURL)
		if err != nil || (dsn.Scheme != "postgres" && dsn.Scheme != "postgresql") || dsn.Query().Get("sslmode") != "verify-full" {
			return fmt.Errorf("production DATABASE_URL must use PostgreSQL URL with sslmode=verify-full")
		}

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

func readSecret(name string) (string, error) {
	value := os.Getenv(name)
	path := os.Getenv(name + "_FILE")
	if value != "" && path != "" {
		return "", fmt.Errorf("%s and %s_FILE cannot both be set", name, name)
	}
	if path == "" {
		return value, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s_FILE: %w", name, err)
	}
	return strings.TrimRight(string(data), "\r\n"), nil
}
