package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/upstream"
)

// Every config table tells listeners when it changes — including from a
// different connection than the one listening.
func TestConfigChangesNotify(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db := migrated(t)
	ready, changed := make(chan struct{}), make(chan struct{}, 16)
	go db.ListenConfig(ctx, func() { close(ready) }, func() { changed <- struct{}{} })
	<-ready

	edits := map[string]func() error{
		"upstreams": func() error {
			return db.PutUpstream(ctx, upstream.Upstream{ID: "x", Adapter: "openaicompat", BaseURL: "https://x.test", Credential: "env:X"})
		},
		"callers":        func() error { return db.PutCeiling(ctx, "oboe", caller.Ceiling{}) },
		"caller_secrets": func() error { _, err := db.AddCallerSecret(ctx, "oboe", caller.Hash{1}); return err },
		"policy_heads": func() error {
			_, err := db.SavePolicy(ctx, "p", []byte(`{"name":"p","models":["*"]}`), "", "")
			return err
		},
		"credentials": func() error { return db.PutCredential(ctx, "x", "sealed", "1234", "") },
		"upstream_models": func() error {
			return db.PutUpstreamModel(ctx, "x", catalog.Explicit{Model: "acme/a", UpstreamModel: "a"}, "")
		},
	}
	for _, table := range []string{"upstreams", "callers", "caller_secrets", "policy_heads", "credentials", "upstream_models"} {
		if err := edits[table](); err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		select {
		case <-changed:
		case <-ctx.Done():
			t.Fatalf("no notification for %s", table)
		}
	}
}
