// Package config reads helm's settings from the environment, once, at boot.
package config

import (
	"fmt"
	"log/slog"
	"time"
)

// Config is everything helm needs to start. Values are parsed and checked
// here so the rest of the program never sees a malformed setting.
type Config struct {
	DatabaseURL    string
	CallerSecrets  string // "oboe:<sha256 hex>,market:<sha256 hex>", parsed by package caller
	APIAddr        string
	AdminAddr      string
	DrainTimeout   time.Duration
	LogLevel       slog.Level
	DataDir        string        // "" = keep nothing on disk (no catalog cache)
	CatalogRefresh time.Duration // 0 = never refetch models.dev
}

// Both listeners default to localhost: binding anything wider has to be an
// explicit choice in the deployment, never a default.
const (
	// A local Postgres as the OS user, the way Homebrew's runs.
	defaultDatabaseURL    = "postgres://localhost:5432/helm?sslmode=disable"
	defaultAPIAddr        = "127.0.0.1:7300"
	defaultAdminAddr      = "127.0.0.1:7301"
	defaultDrainTimeout   = 60 * time.Second
	defaultCatalogRefresh = 24 * time.Hour
)

// Getenv looks up one environment variable; os.Getenv in production, a map
// in tests.
type Getenv func(key string) string

// Load reads the environment. It fails on any value that doesn't parse,
// naming the variable.
func Load(getenv Getenv) (Config, error) {
	cfg := Config{
		DatabaseURL:    orDefault(getenv("HELM_DATABASE_URL"), defaultDatabaseURL),
		CallerSecrets:  getenv("HELM_CALLER_SECRETS"),
		APIAddr:        orDefault(getenv("HELM_API_ADDR"), defaultAPIAddr),
		AdminAddr:      orDefault(getenv("HELM_ADMIN_ADDR"), defaultAdminAddr),
		DrainTimeout:   defaultDrainTimeout,
		LogLevel:       slog.LevelInfo,
		DataDir:        getenv("HELM_DATA_DIR"),
		CatalogRefresh: defaultCatalogRefresh,
	}
	if err := duration(getenv, "HELM_DRAIN_TIMEOUT", &cfg.DrainTimeout, false); err != nil {
		return Config{}, err
	}
	if err := duration(getenv, "HELM_CATALOG_REFRESH", &cfg.CatalogRefresh, true); err != nil {
		return Config{}, err
	}
	if v := getenv("HELM_LOG_LEVEL"); v != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(v)); err != nil {
			return Config{}, fmt.Errorf("HELM_LOG_LEVEL: want debug, info, warn or error, got %q", v)
		}
	}
	return cfg, nil
}

// duration reads an optional duration into dst. zeroOK allows "0" (off).
func duration(getenv Getenv, key string, dst *time.Duration, zeroOK bool) error {
	v := getenv(key)
	if v == "" {
		return nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < 0 || (d == 0 && !zeroOK) {
		return fmt.Errorf("%s: want a positive duration like 60s, got %q", key, v)
	}
	*dst = d
	return nil
}

func orDefault(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
