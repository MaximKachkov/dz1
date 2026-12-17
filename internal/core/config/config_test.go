package config_test

import (
	"strings"
	"testing"
	"time"

	"users-api/internal/core/config"
)

func setEnvironment(t *testing.T) {
	t.Helper()
	t.Setenv("DATABASE_URL", "postgres://example:example@127.0.0.1:5432/users")
	t.Setenv("JWT_ACCESS_SECRET", "access-secret")
	t.Setenv("JWT_REFRESH_SECRET", "refresh-secret")
	t.Setenv("HTTP_ADDR", "")
	t.Setenv("JWT_ACCESS_TTL", "")
	t.Setenv("JWT_REFRESH_TTL", "")
}

func TestLoad(t *testing.T) {
	setEnvironment(t)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != "127.0.0.1:8080" || cfg.AccessTTL != 15*time.Minute || cfg.RefreshTTL != 30*24*time.Hour {
		t.Fatal("default HTTP address or token lifetimes differ from the local settings")
	}

	t.Setenv("HTTP_ADDR", "127.0.0.1:9000")
	t.Setenv("JWT_ACCESS_TTL", "2m")
	t.Setenv("JWT_REFRESH_TTL", "48h")
	cfg, err = config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != "127.0.0.1:9000" || cfg.AccessTTL != 2*time.Minute || cfg.RefreshTTL != 48*time.Hour {
		t.Fatal("HTTP address and token lifetimes should reflect explicit configuration")
	}
}

func TestLoadRejectsInvalidEnvironment(t *testing.T) {
	for _, tc := range []struct {
		name  string
		key   string
		value string
	}{
		{name: "missing database URL", key: "DATABASE_URL"},
		{name: "missing access secret", key: "JWT_ACCESS_SECRET", value: " "},
		{name: "missing refresh secret", key: "JWT_REFRESH_SECRET"},
		{name: "shared signing secrets", key: "JWT_REFRESH_SECRET", value: "access-secret"},
		{name: "invalid access TTL", key: "JWT_ACCESS_TTL", value: "later"},
		{name: "negative refresh TTL", key: "JWT_REFRESH_TTL", value: "-2m"},
		{name: "sub-second access TTL", key: "JWT_ACCESS_TTL", value: "1ms"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setEnvironment(t)
			t.Setenv(tc.key, tc.value)
			_, err := config.Load()
			if err == nil || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("expected a configuration error for %s, got %v", tc.key, err)
			}
		})
	}
}
