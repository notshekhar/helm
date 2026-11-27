package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/notshekhar/helm/internal/adapter"
	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/config"
	"github.com/notshekhar/helm/internal/dashboard"
	"github.com/notshekhar/helm/internal/download"
	"github.com/notshekhar/helm/internal/reload"
	"github.com/notshekhar/helm/internal/route"
	"github.com/notshekhar/helm/internal/seen"
	"github.com/notshekhar/helm/internal/server"
	"github.com/notshekhar/helm/internal/storage"
)

// runServe is the production entry: settings from the environment only,
// JSON logs, and a schema `helm migrate` has already brought up to date.
func runServe(args []string) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := storage.Open(ctx, cfg.DatabaseURL, storage.Options{})
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.RequireMigrated(ctx); err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))
	return serve(ctx, db, cfg, logger, nil)
}

// serve wires the database, router, admin API and server together and runs
// until ctx ends, then drains. ready, when set, runs once the config is
// loaded, just before the listeners open.
func serve(ctx context.Context, db storage.Store, cfg config.Config, logger *slog.Logger, ready func()) error {
	envSecrets, err := caller.ParseSecrets(cfg.CallerSecrets)
	if err != nil {
		return err
	}
	keys, err := openProviderKeys(ctx, db, logger)
	if err != nil {
		return err
	}
	models := adapter.New(keys.resolver())
	holder, err := loadSnapshot(ctx, db, cfg, envSecrets, keys.ready(models), logger)
	if err != nil {
		return err
	}
	reloader := &reload.Reloader{Holder: holder, Source: db, EnvSecrets: envSecrets, Refresh: keys.refresh, Logger: logger}
	go reloader.Run(ctx, db.ListenConfig)
	refresher := catalogRefresher(holder, cfg, logger)
	if cfg.CatalogRefresh > 0 {
		go refresher.Run(ctx)
	}
	writer, err := startUsage(ctx, db, cfg, logger)
	if err != nil {
		return err
	}
	defer writer.Close() // after the drain below, before the database closes

	inline := seen.New(db, logger, time.Now)
	go inline.Run(ctx)
	router := route.New(route.Deps{Snapshots: holder, Models: models, Downloader: download.New(), Usage: writer, Inline: inline})
	adminAPI, err := newAdmin(running{db: db, holder: holder, keys: keys, reloader: reloader, router: router, refresher: refresher})
	if err != nil {
		return err
	}
	srv := server.New(server.Deps{Logger: logger, Callers: holder, DB: db, Router: router,
		Admin: adminAPI, Dashboard: dashboard.Handler()})
	if ready != nil {
		ready()
	}
	return srv.Run(ctx, server.Addrs{API: cfg.APIAddr, Admin: cfg.AdminAddr}, cfg.DrainTimeout)
}
