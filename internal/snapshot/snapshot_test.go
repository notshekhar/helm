package snapshot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/policy"
	"github.com/notshekhar/helm/internal/upstream"
)

var clock = func() time.Time { return time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC) }

var acme = []upstream.Upstream{{ID: "acme", CatalogKey: "acme", Enabled: true}}

// rawWith lists n priced chat models under the "acme" provider.
func rawWith(n int) catalog.Raw {
	models := map[string]catalog.RawModel{}
	for i := range n {
		id := fmt.Sprintf("acme/m%d", i)
		models[id] = catalog.RawModel{Name: id, Cost: &catalog.RawCost{Input: 1, Output: 1}}
	}
	return catalog.Raw{"acme": {Models: models}}
}

// holder builds a holder over ups with no policies or callers.
func holder(t *testing.T, raw catalog.Raw, ups []upstream.Upstream) *Holder {
	t.Helper()
	h, err := New(raw, Config{Upstreams: ups}, Options{Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestDisabledUpstreamsServeNothing(t *testing.T) {
	ups := []upstream.Upstream{
		{ID: "acme", CatalogKey: "acme", Enabled: true},
		{ID: "acme-old-key", CatalogKey: "acme", Enabled: false},
	}
	snap := holder(t, rawWith(3), ups).Current()
	for _, m := range snap.Catalog.Models() {
		for _, ep := range snap.Catalog.Endpoints(m) {
			if ep.Upstream != "acme" {
				t.Fatalf("a disabled upstream got an endpoint: %s", ep.ID())
			}
		}
	}
	if _, ok := snap.Upstreams["acme-old-key"]; !ok {
		t.Error("disabled upstreams are still listed, just unused")
	}
}

// An enabled upstream that can't be called (no key) serves nothing and is
// listed with the reason; a policy can't be checked against an empty
// catalog, so a fresh install with no keys still builds.
func TestUpstreamsWithoutKeysAreSkipped(t *testing.T) {
	noKey := func(up upstream.Upstream) error {
		if up.ID == "acme" {
			return errors.New("ACME_KEY is not set")
		}
		return nil
	}
	h, err := New(rawWith(3), Config{Upstreams: acme, Policies: []*policy.Policy{mustPolicy(t, `{"name":"chat","models":["acme/*"]}`)}},
		Options{Now: clock, Ready: noKey})
	if err != nil {
		t.Fatalf("no keys must not stop a build: %v", err)
	}
	snap := h.Current()
	if len(snap.Catalog.Models()) != 0 || snap.NotReady["acme"] != "ACME_KEY is not set" {
		t.Fatalf("models %v, not ready %v", snap.Catalog.Models(), snap.NotReady)
	}
	if _, err := h.Replace(Config{Upstreams: acme, Policies: []*policy.Policy{mustPolicy(t, `{"name":"chat","models":["nobody/*"]}`)}}); err != nil {
		t.Errorf("an empty catalog checks no policy: %v", err)
	}
}

func TestReplaceCatalog(t *testing.T) {
	h := holder(t, rawWith(100), acme)

	if _, err := h.ReplaceCatalog(rawWith(50)); err == nil {
		t.Fatal("halving the endpoints must be refused")
	}
	if h.Current().Version != 1 || h.Current().Catalog.EndpointCount() != 100 {
		t.Fatal("a refused refresh must leave the current snapshot serving")
	}

	next, err := h.ReplaceCatalog(rawWith(110))
	if err != nil || next.Version != 2 || h.Current() != next {
		t.Fatalf("a good refresh swaps in version 2: %+v, %v", next, err)
	}
}

func TestRefreshOnceCachesTheGoodResult(t *testing.T) {
	h := holder(t, rawWith(100), acme)
	cache := filepath.Join(t.TempDir(), "nested", "catalog.json.gz")
	r := Refresher{
		Holder:    h,
		Fetch:     func(context.Context) (catalog.Raw, error) { return rawWith(120), nil },
		CachePath: cache,
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	r.RefreshOnce(context.Background())

	if h.Current().Version != 2 {
		t.Fatal("refresh did not swap")
	}
	raw, source, err := BootCatalog(cache)
	if err != nil || source != "cache "+cache || raw.ModelCount() != 120 {
		t.Fatalf("the next boot must start from the cache: %s, %d models, %v", source, raw.ModelCount(), err)
	}
}

func TestRefreshOnceKeepsServingOnFailure(t *testing.T) {
	h := holder(t, rawWith(100), acme)
	r := Refresher{
		Holder: h,
		Fetch:  func(context.Context) (catalog.Raw, error) { return nil, errors.New("models.dev down") },
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	r.RefreshOnce(context.Background())
	if h.Current().Version != 1 {
		t.Fatal("a failed fetch must not change the snapshot")
	}
}

func TestBootCatalogFallsBackToEmbedded(t *testing.T) {
	corrupt := filepath.Join(t.TempDir(), "catalog.json.gz")
	if err := os.WriteFile(corrupt, []byte("not gzip"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", corrupt, filepath.Join(t.TempDir(), "missing.gz")} {
		raw, source, err := BootCatalog(path)
		if err != nil || source != "embedded snapshot" || raw.ModelCount() < 100 {
			t.Errorf("BootCatalog(%q) = %s, %d models, %v", path, source, raw.ModelCount(), err)
		}
	}
}
