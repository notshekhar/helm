package main

import (
	"context"
	"log/slog"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/config"
	"github.com/notshekhar/helm/internal/reload"
	"github.com/notshekhar/helm/internal/snapshot"
	"github.com/notshekhar/helm/internal/storage"
	"github.com/notshekhar/helm/internal/upstream"
)

// loadSnapshot builds the first snapshot from the database's config and
// the best catalog available without the network. A config that fails a
// check stops boot.
func loadSnapshot(ctx context.Context, db storage.Store, cfg config.Config, envSecrets []caller.Secret,
	ready func(upstream.Upstream) error, logger *slog.Logger) (*snapshot.Holder, error) {
	conf, err := reload.Load(ctx, db, envSecrets)
	if err != nil {
		return nil, err
	}
	raw, source, err := snapshot.BootCatalog(catalogCachePath(cfg))
	if err != nil {
		return nil, err
	}
	holder, err := snapshot.New(raw, conf, snapshot.Options{Now: time.Now, Ready: ready})
	if err != nil {
		return nil, err
	}
	snap := holder.Current()
	if len(snap.NotReady) > 0 {
		logger.Warn("upstream skipped until it has a key: set one on the dashboard (Upstreams → Set key) or in ~/.helm/.env",
			"upstreams", strings.Join(slices.Sorted(maps.Keys(snap.NotReady)), ","))
	}
	logger.Info("snapshot built", "catalog", source, "upstreams", len(snap.Upstreams), "policies", len(snap.Policies),
		"models", len(snap.Catalog.Models()), "endpoints", snap.Catalog.EndpointCount(),
		"unmapped", len(snap.Catalog.Unmapped()))
	return holder, nil
}

func catalogRefresher(holder *snapshot.Holder, cfg config.Config, logger *slog.Logger) snapshot.Refresher {
	return snapshot.Refresher{
		Holder: holder,
		Fetch: func(ctx context.Context) (catalog.Raw, error) {
			return catalog.Fetch(ctx, http.DefaultClient, catalog.ModelsDevURL)
		},
		CachePath: catalogCachePath(cfg),
		Every:     cfg.CatalogRefresh,
		Logger:    logger,
	}
}

func catalogCachePath(cfg config.Config) string {
	if cfg.DataDir == "" {
		return ""
	}
	return filepath.Join(cfg.DataDir, "catalog.json.gz")
}
