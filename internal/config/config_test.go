package config

import (
	"os"
	"strings"
	"testing"
)

var validEnv = map[string]string{
	"ENV":                      "prod",
	"PORT":                     "8080",
	"SSO_URL":                  "sso:50051",
	"REQUEST_TIMEOUT":          "15",
	"LOGIN_CACHE_TTL":          "24",
	"WSCONNS_PER_IP":           "5",
	"JWT_SECRET":               "super-secret",
	"JWT_ISSUER":               "issuer",
	"JWT_AUDIENCE":             "audience",
	"JWT_COOKIE":               "session",
	"DB_HOST":                  "postgres",
	"DB_PORT":                  "5432",
	"POSTGRES_USER":            "chat",
	"POSTGRES_PASSWORD":        "chat-password",
	"POSTGRES_DB":              "chat",
	"REDIS_HOST":               "redis",
	"REDIS_PORT":               "6379",
	"REDIS_PASSWORD":           "redis-password",
	"REDIS_DB":                 "1",
	"KAFKA_HOST":               "kafka",
	"KAFKA_PORT":               "9092",
	"IP_RATE_LIMIT":            "20",
	"IP_RATE_MAX_BURST":        "40",
	"IP_RATE_CLEANUP_INTERVAL": "60",
	"IP_RATE_IDLE_LIFETIME":    "120",
}

func setValidEnv(t *testing.T) {
	t.Helper()

	for key, value := range validEnv {
		t.Setenv(key, value)
	}
}

func TestLoad_ValidEnvironment(t *testing.T) {
	setValidEnv(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Env != "prod" || cfg.Port != "8080" {
		t.Fatalf("unexpected service config: env=%q port=%q", cfg.Env, cfg.Port)
	}
	if cfg.JWT.SecretKey != "super-secret" {
		t.Fatalf("JWT secret = %q", cfg.JWT.SecretKey)
	}
	if cfg.DB.Password != "chat-password" {
		t.Fatalf("DB password = %q", cfg.DB.Password)
	}
	if cfg.Redis.DB != 1 || cfg.RateLimiter.MaxBurst != 40 {
		t.Fatalf("unexpected int config: redis_db=%d max_burst=%d", cfg.Redis.DB, cfg.RateLimiter.MaxBurst)
	}
}

func TestLoad_MissingRequiredVariable(t *testing.T) {
	setValidEnv(t)
	if err := os.Unsetenv("PORT"); err != nil {
		t.Fatalf("unset PORT: %v", err)
	}

	_, err := Load()
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "PORT") {
		t.Fatalf("error = %v, want PORT mention", err)
	}
}

func TestLoad_InvalidInteger(t *testing.T) {
	setValidEnv(t)
	t.Setenv("REQUEST_TIMEOUT", "not-a-number")

	_, err := Load()
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "not-a-number") {
		t.Fatalf("error = %v, want invalid value mention", err)
	}
}

func TestLoad_EmptyValuesAreAccepted(t *testing.T) {
	setValidEnv(t)
	t.Setenv("JWT_SECRET", "")
	t.Setenv("ENV", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.JWT.SecretKey != "" || cfg.Env != "" {
		t.Fatalf("empty values were not preserved: env=%q secret=%q", cfg.Env, cfg.JWT.SecretKey)
	}
}

func TestLoad_UnknownEnvironmentIsReturnedAsIs(t *testing.T) {
	setValidEnv(t)
	t.Setenv("ENV", "staging")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Env != "staging" {
		t.Fatalf("env = %q, want staging", cfg.Env)
	}
}
