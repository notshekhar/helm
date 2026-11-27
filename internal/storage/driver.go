package storage

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"sync"
)

// Driver opens one kind of database.
type Driver interface {
	Open(ctx context.Context, url string, opts Options) (Store, error)
}

// Options are how helm wants the database opened.
type Options struct {
	// Create makes the database when the server has none by that name
	// yet (`helm start`); without it a missing database is an error.
	Create bool
}

var (
	mu      sync.RWMutex
	drivers = map[string]Driver{}
)

// Register makes a driver serve URLs with this scheme. Adapters call it
// from init; registering a scheme twice is a programming error.
func Register(scheme string, d Driver) {
	mu.Lock()
	defer mu.Unlock()
	if _, dup := drivers[scheme]; dup {
		panic("storage: two drivers for " + scheme)
	}
	drivers[scheme] = d
}

// Open opens the database rawURL names with the driver for its scheme.
func Open(ctx context.Context, rawURL string, opts Options) (Store, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" {
		return nil, fmt.Errorf("database URL %q: want scheme://…", redact(rawURL))
	}
	mu.RLock()
	d, ok := drivers[u.Scheme]
	mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("database URL: no driver for %q (have %s)", u.Scheme, strings.Join(Schemes(), ", "))
	}
	return d.Open(ctx, rawURL, opts)
}

// Schemes lists the registered schemes, sorted.
func Schemes() []string {
	mu.RLock()
	defer mu.RUnlock()
	return slices.Sorted(maps.Keys(drivers))
}

// redact drops a password from a URL before it goes into an error.
func redact(rawURL string) string {
	if u, err := url.Parse(rawURL); err == nil {
		return u.Redacted()
	}
	return "(unparseable)"
}
