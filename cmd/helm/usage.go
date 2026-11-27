package main

import (
	"context"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/notshekhar/helm/internal/config"
	"github.com/notshekhar/helm/internal/storage"
	"github.com/notshekhar/helm/internal/usage"
)

// startUsage runs the storage's usage upkeep now, keeps it up
// daily, and starts the writer. Close the writer only after the server has
// drained, so the last requests' events are stored too.
func startUsage(ctx context.Context, db storage.Store, cfg config.Config, logger *slog.Logger) (*usage.Writer, error) {
	if err := db.Upkeep(ctx, time.Now()); err != nil {
		return nil, err
	}
	go dailyUpkeep(ctx, db, logger)
	return usage.NewWriter(db, spillDir(cfg), logger), nil
}

// dailyUpkeep runs the storage's usage upkeep once a day.
func dailyUpkeep(ctx context.Context, db storage.Store, logger *slog.Logger) {
	daily := time.NewTicker(24 * time.Hour)
	defer daily.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-daily.C:
			if err := db.Upkeep(ctx, time.Now()); err != nil {
				logger.Error("usage upkeep failed", "err", err)
			}
		}
	}
}

// spillDir is where usage waits while the database is away; without a data dir
// there's nowhere, and such events are dropped loudly.
func spillDir(cfg config.Config) string {
	if cfg.DataDir == "" {
		return ""
	}
	return filepath.Join(cfg.DataDir, "spill")
}
