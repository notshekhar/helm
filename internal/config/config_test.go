package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

func env(vars map[string]string) Getenv {
	return func(key string) string { return vars[key] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(map[string]string{}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DatabaseURL != "postgres://localhost:5432/helm?sslmode=disable" {
		t.Errorf("want a local Postgres by default, got %q", cfg.DatabaseURL)
	}
	if cfg.APIAddr != "127.0.0.1:7300" || cfg.AdminAddr != "127.0.0.1:7301" {
		t.Errorf("listeners must default to localhost, got %q and %q", cfg.APIAddr, cfg.AdminAddr)
	}
	if cfg.DataDir != "" || cfg.CatalogRefresh != 24*time.Hour {
		t.Errorf("no data dir and a daily catalog refresh by default, got %q %v", cfg.DataDir, cfg.CatalogRefresh)
	}
	if cfg.DrainTimeout != time.Minute || cfg.LogLevel != slog.LevelInfo {
		t.Errorf("got drain %v, level %v", cfg.DrainTimeout, cfg.LogLevel)
	}
}

func TestLoadOverrides(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"HELM_DATABASE_URL":    "postgres://x",
		"HELM_API_ADDR":        "10.0.0.2:9000",
		"HELM_DRAIN_TIMEOUT":   "5s",
		"HELM_LOG_LEVEL":       "debug",
		"HELM_CATALOG_REFRESH": "0",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.APIAddr != "10.0.0.2:9000" || cfg.DrainTimeout != 5*time.Second || cfg.LogLevel != slog.LevelDebug || cfg.CatalogRefresh != 0 {
		t.Errorf("overrides not applied: %+v", cfg)
	}
}

func TestLoadRejects(t *testing.T) {
	cases := map[string]struct {
		vars map[string]string
		want string
	}{
		"bad drain timeout": {map[string]string{"HELM_DATABASE_URL": "x", "HELM_DRAIN_TIMEOUT": "soon"}, "HELM_DRAIN_TIMEOUT"},
		"negative drain":    {map[string]string{"HELM_DATABASE_URL": "x", "HELM_DRAIN_TIMEOUT": "-1s"}, "HELM_DRAIN_TIMEOUT"},
		"bad log level":     {map[string]string{"HELM_DATABASE_URL": "x", "HELM_LOG_LEVEL": "loud"}, "HELM_LOG_LEVEL"},
		"zero drain":        {map[string]string{"HELM_DATABASE_URL": "x", "HELM_DRAIN_TIMEOUT": "0"}, "HELM_DRAIN_TIMEOUT"},
		"negative refresh":  {map[string]string{"HELM_DATABASE_URL": "x", "HELM_CATALOG_REFRESH": "-1h"}, "HELM_CATALOG_REFRESH"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load(env(tc.vars))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want an error naming %s, got %v", tc.want, err)
			}
		})
	}
}
