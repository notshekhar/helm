package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/notshekhar/helm/internal/config"
	"github.com/notshekhar/helm/internal/storage"
)

// postgresWait is how long to wait for the default Postgres before falling
// back to SQLite: long enough for a local server to answer, short enough
// that a machine without one starts at once.
const postgresWait = 3 * time.Second

// sqliteFile is the fallback database, inside helm's home.
const sqliteFile = "helm.db"

// openDatabase is the database `helm start` and the one-shot commands
// share: HELM_DATABASE_URL when it is set, and otherwise the local
// Postgres, or a SQLite file in helm's home when no Postgres answers. A
// fallback starts on a fresh database; nothing is copied across. create
// makes the database when it's missing (start does; the others don't).
// `helm serve` doesn't come here: in production a missing database is an
// error, not a reason to switch.
func openDatabase(ctx context.Context, cfg config.Config, create bool, logger *slog.Logger) (storage.Store, error) {
	if os.Getenv("HELM_DATABASE_URL") != "" {
		return open(ctx, cfg.DatabaseURL, create)
	}
	try, cancel := context.WithTimeout(ctx, postgresWait)
	defer cancel()
	db, err := storage.Open(try, cfg.DatabaseURL, storage.Options{Create: create})
	if err == nil {
		return db, nil
	}
	home, herr := config.Home(os.Getenv)
	if herr != nil {
		return nil, herr
	}
	file := filepath.Join(home, sqliteFile)
	logger.Info("no local Postgres; using SQLite", "file", file, "postgres", err)
	return open(ctx, "sqlite://"+file, create)
}

func open(ctx context.Context, url string, create bool) (storage.Store, error) {
	db, err := storage.Open(ctx, url, storage.Options{Create: create})
	if err != nil {
		return nil, fmt.Errorf("%w\n  is the database running? Set HELM_DATABASE_URL in ~/.helm/.env, or unset it to use SQLite", err)
	}
	return db, nil
}

// openForCommand is openDatabase for the one-shot commands, which never
// make a database: they run against the one start made.
func openForCommand(ctx context.Context) (storage.Store, error) {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return nil, err
	}
	return openDatabase(ctx, cfg, false, slog.Default())
}
