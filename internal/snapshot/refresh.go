package snapshot

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/notshekhar/helm/internal/catalog"
)

// BootCatalog picks the models.dev data to start from: the last good fetch
// cached on disk, else the snapshot built into the binary. Boot never
// waits on the network.
func BootCatalog(cachePath string) (catalog.Raw, string, error) {
	if cachePath != "" {
		if raw, err := readCache(cachePath); err == nil {
			return raw, "cache " + cachePath, nil
		}
	}
	raw, err := catalog.Embedded()
	return raw, "embedded snapshot", err
}

// Refresher fetches models.dev on a schedule and swaps in each good result.
type Refresher struct {
	Holder    *Holder
	Fetch     func(context.Context) (catalog.Raw, error)
	CachePath string // "" = don't cache to disk
	Every     time.Duration
	Logger    *slog.Logger
}

// Run refreshes once right away, then every r.Every, until ctx ends.
func (r Refresher) Run(ctx context.Context) {
	ticker := time.NewTicker(r.Every)
	defer ticker.Stop()
	for {
		r.RefreshOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// RefreshOnce fetches, swaps and caches. Any failure keeps the current
// catalog serving and is only logged.
func (r Refresher) RefreshOnce(ctx context.Context) {
	snap, err := r.Refresh(ctx)
	if err != nil {
		r.Logger.Warn("catalog refresh failed; keeping the current catalog", "err", err)
		return
	}
	r.Logger.Info("catalog refreshed", "version", snap.Version,
		"models", len(snap.Catalog.Models()), "endpoints", snap.Catalog.EndpointCount())
}

// Refresh is one refresh, its outcome returned — for an operator who
// asked for it and is waiting on the answer. A good catalog is cached;
// a cache write that fails is logged, since the swap already happened.
func (r Refresher) Refresh(ctx context.Context) (*Snapshot, error) {
	raw, err := r.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	snap, err := r.Holder.ReplaceCatalog(raw)
	if err != nil {
		return nil, fmt.Errorf("refused: %w", err)
	}
	if r.CachePath != "" {
		if err := writeCache(r.CachePath, raw); err != nil {
			r.Logger.Warn("catalog cache not written", "path", r.CachePath, "err", err)
		}
	}
	return snap, nil
}

func readCache(path string) (catalog.Raw, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return catalog.ReadSnapshot(f)
}

// writeCache writes to a temporary file and renames it over the cache, so a
// crash mid-write never leaves a half file that the next boot would read.
func writeCache(path string, raw catalog.Raw) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".catalog-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if err := catalog.WriteSnapshot(tmp, raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
