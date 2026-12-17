package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

type Config struct {
	DatabaseURL   string
	HTTPAddr      string
	AccessSecret  string
	RefreshSecret string
	AccessTTL     time.Duration
	RefreshTTL    time.Duration
}

func Load() (Config, error) {
	cfg := Config{
		DatabaseURL:   os.Getenv("DATABASE_URL"),
		HTTPAddr:      os.Getenv("HTTP_ADDR"),
		AccessSecret:  os.Getenv("JWT_ACCESS_SECRET"),
		RefreshSecret: os.Getenv("JWT_REFRESH_SECRET"),
	}
	if cfg.HTTPAddr == "" {
		cfg.HTTPAddr = "127.0.0.1:8080"
	}
	for _, required := range []struct{ name, value string }{
		{"DATABASE_URL", cfg.DatabaseURL},
		{"JWT_ACCESS_SECRET", cfg.AccessSecret},
		{"JWT_REFRESH_SECRET", cfg.RefreshSecret},
	} {
		if strings.TrimSpace(required.value) == "" {
			return Config{}, fmt.Errorf("%s is required", required.name)
		}
	}
	if cfg.AccessSecret == cfg.RefreshSecret {
		return Config{}, errors.New("JWT_REFRESH_SECRET must differ from JWT_ACCESS_SECRET")
	}

	var err error
	cfg.AccessTTL, err = tokenTTL("JWT_ACCESS_TTL", 15*time.Minute)
	if err != nil {
		return Config{}, err
	}
	cfg.RefreshTTL, err = tokenTTL("JWT_REFRESH_TTL", 30*24*time.Hour)
	if err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func tokenTTL(name string, fallback time.Duration) (time.Duration, error) {
	value := os.Getenv(name)
	if value == "" {
		return fallback, nil
	}
	duration, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", name, err)
	}
	if duration < time.Second {
		return 0, fmt.Errorf("%s must be at least 1s", name)
	}
	return duration, nil
}
