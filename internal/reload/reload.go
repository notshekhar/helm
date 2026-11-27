// Package reload rebuilds the snapshot from the database: at boot, after
// an admin change, and whenever any helm instance commits one (NOTIFY).
package reload

import (
	"context"
	"log/slog"
	"time"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/policy"
	"github.com/notshekhar/helm/internal/snapshot"
	"github.com/notshekhar/helm/internal/upstream"
)

// Source is the database, as far as the snapshot goes; *store.DB in
// production. Reads join the transaction ctx carries.
type Source interface {
	ListUpstreams(ctx context.Context) ([]upstream.Upstream, error)
	NamedPolicies(ctx context.Context) ([]*policy.Policy, error)
	Ceilings(ctx context.Context) (map[caller.ID]caller.Ceiling, error)
	CallerSecrets(ctx context.Context) ([]caller.Secret, error)
	CatalogOverrides(ctx context.Context) (catalog.Overrides, error)
	UpstreamModels(ctx context.Context) (map[string][]catalog.Explicit, error)
}

// Load reads the operator config. envSecrets (HELM_CALLER_SECRETS) add to
// the table's, so a secret can be set without the dashboard.
func Load(ctx context.Context, src Source, envSecrets []caller.Secret) (snapshot.Config, error) {
	var cfg snapshot.Config
	var err error
	if cfg.Upstreams, err = src.ListUpstreams(ctx); err != nil {
		return cfg, err
	}
	if cfg.Policies, err = src.NamedPolicies(ctx); err != nil {
		return cfg, err
	}
	if cfg.Ceilings, err = src.Ceilings(ctx); err != nil {
		return cfg, err
	}
	if cfg.Overrides, err = src.CatalogOverrides(ctx); err != nil {
		return cfg, err
	}
	if cfg.Models, err = src.UpstreamModels(ctx); err != nil {
		return cfg, err
	}
	secrets, err := src.CallerSecrets(ctx)
	if err != nil {
		return cfg, err
	}
	cfg.Callers, err = caller.NewRegistry(append(secrets, envSecrets...))
	return cfg, err
}

// Reloader keeps a holder in step with the database.
type Reloader struct {
	Holder     *snapshot.Holder
	Source     Source
	EnvSecrets []caller.Secret
	// Refresh runs before each swap — in production, decrypting stored
	// provider keys, so an upstream switched to a stored key has it.
	Refresh func(context.Context) error
	Logger  *slog.Logger
}

// Check reports whether the config as ctx's transaction sees it would
// build; the admin API refuses an edit that wouldn't.
func (r *Reloader) Check(ctx context.Context) error {
	cfg, err := Load(ctx, r.Source, r.EnvSecrets)
	if err != nil {
		return err
	}
	return r.Holder.Check(cfg)
}

// Reload rebuilds from the database and swaps the result in. On any
// failure the current snapshot keeps serving.
func (r *Reloader) Reload(ctx context.Context) error {
	cfg, err := Load(ctx, r.Source, r.EnvSecrets)
	if err == nil && r.Refresh != nil {
		err = r.Refresh(ctx)
	}
	if err != nil {
		r.Logger.Error("config reload failed; keeping the current snapshot", "err", err)
		return err
	}
	snap, err := r.Holder.Replace(cfg)
	if err != nil {
		r.Logger.Error("config refused; keeping the current snapshot", "version", snap.Version, "err", err)
		return err
	}
	r.Logger.Info("config reloaded", "version", snap.Version, "policies", len(snap.Policies), "upstreams", len(snap.Upstreams))
	return nil
}

// Listen is store.DB.ListenConfig: ready once listening, changed per
// notification, an error when the connection ends.
type Listen func(ctx context.Context, ready, changed func()) error

// Reconnect backoff for a dropped LISTEN connection.
const (
	minBackoff = time.Second
	maxBackoff = 30 * time.Second
)

// Run reloads on every notification until ctx ends, reconnecting when the
// connection drops and reloading on each (re)connect, since changes made
// while disconnected sent no notification we heard. Notifications that
// arrive during a reload fold into one more.
func (r *Reloader) Run(ctx context.Context, listen Listen) {
	kick := make(chan struct{}, 1)
	signal := func() {
		select {
		case kick <- struct{}{}:
		default:
		}
	}
	go r.reloadOnKick(ctx, kick)
	backoff := minBackoff
	for ctx.Err() == nil {
		connected := false
		err := listen(ctx, func() { connected = true; signal() }, signal)
		if ctx.Err() != nil {
			return
		}
		if connected {
			backoff = minBackoff
		}
		r.Logger.Warn("config listener dropped; reconnecting", "err", err, "in", backoff)
		select {
		case <-ctx.Done():
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

func (r *Reloader) reloadOnKick(ctx context.Context, kick <-chan struct{}) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-kick:
			r.Reload(ctx) // logged inside; nothing more to do with the error here
		}
	}
}
