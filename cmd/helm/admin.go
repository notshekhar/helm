package main

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/notshekhar/helm/internal/adapter"
	"github.com/notshekhar/helm/internal/admin"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/operator"
	"github.com/notshekhar/helm/internal/reload"
	"github.com/notshekhar/helm/internal/route"
	"github.com/notshekhar/helm/internal/snapshot"
	"github.com/notshekhar/helm/internal/storage"
)

// running is what serve assembled that the admin API reaches into.
type running struct {
	db        storage.Store
	holder    *snapshot.Holder
	keys      *providerKeys
	reloader  *reload.Reloader
	router    *route.Router
	refresher snapshot.Refresher
}

// newAdmin builds the admin API over helm's database.
func newAdmin(r running) (http.Handler, error) {
	return admin.Handler(admin.Deps{
		Operators:   operator.New(r.db.Operators(), time.Now),
		Audit:       r.db,
		Atomic:      r.db.Atomic,
		Credentials: r.db,
		Keyring:     r.keys.ring,
		StoredKeys:  r.keys.stored,
		TestKey:     keyTester(r.holder),
		Upstreams:   r.db,
		Policies:    r.db,
		Callers:     r.db,
		Overrides:   r.db,
		Inline:      r.db,
		Snapshots:   r.holder,
		Reloader:    r.reloader,
		Router:      r.router,
		Usage:       r.db,
		ReloadCatalog: func(ctx context.Context) error {
			_, err := r.refresher.Refresh(ctx)
			return err
		},
		TestUpstream: upstreamTester(r.holder, r.keys),
		Now:          time.Now,
	})
}

// upstreamTester probes an upstream with the key it's configured with.
func upstreamTester(holder *snapshot.Holder, keys *providerKeys) func(context.Context, string) error {
	test := keyTester(holder)
	return func(ctx context.Context, id string) error {
		up := holder.Current().Upstreams[id]
		key, err := keys.resolver().Resolve(up.Credential)
		if err != nil {
			return err
		}
		return test(ctx, id, key)
	}
}

// keyTester probes an upstream with a candidate key, on the cheapest
// language model it serves — the test costs a fraction of a cent.
func keyTester(holder *snapshot.Holder) admin.KeyTester {
	return func(ctx context.Context, upstreamID, key string) error {
		snap := holder.Current()
		up, ok := snap.Upstreams[upstreamID]
		if !ok {
			return fmt.Errorf("no upstream %s", upstreamID)
		}
		ep, ok := cheapestLanguage(snap.Catalog, upstreamID)
		if !ok {
			return fmt.Errorf("upstream %s serves no language model to test with", upstreamID)
		}
		return adapter.ProbeKey(ctx, up, ep.UpstreamModel, key)
	}
}

func cheapestLanguage(cat *catalog.Catalog, upstreamID string) (catalog.Endpoint, bool) {
	var best catalog.Endpoint
	found := false
	for _, m := range cat.Models() {
		for _, ep := range cat.Endpoints(m) {
			if ep.Upstream != upstreamID || ep.Kind != catalog.KindLanguage {
				continue
			}
			if !found || ep.Price.Input+ep.Price.Output < best.Price.Input+best.Price.Output {
				best, found = ep, true
			}
		}
	}
	return best, found
}
