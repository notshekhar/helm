// Package seen records which inline policies products send, so an
// operator can list them and promote one to a named policy. It works in
// the background: a request never waits on it, and when the queue is
// full a sighting is dropped rather than slowing anyone down.
package seen

import (
	"context"
	"log/slog"
	"time"

	"github.com/notshekhar/helm/internal/lru"
)

// Store is where sightings land; *store.DB in production.
type Store interface {
	SeenInline(ctx context.Context, hash, caller, label string, body []byte) error
	TouchInline(ctx context.Context, hash string) error
}

const (
	// queueSize bounds sightings waiting to be written.
	queueSize = 1000
	// touchEvery is how stale "last seen" may get: a hash used every
	// second costs one write per period, not one per request.
	touchEvery = 10 * time.Minute
	// tracked is how many hashes remember their last write; it matches
	// the inline cache, far above what products send.
	tracked = 1000
	// writeTimeout bounds one write, so a stuck database can't pile up.
	writeTimeout = 5 * time.Second
)

// sighting is one use; a nil body is a repeat (only last_seen moves).
type sighting struct {
	hash, caller, label string
	body                []byte
}

// Recorder queues sightings for Run to write.
type Recorder struct {
	store   Store
	logger  *slog.Logger
	now     func() time.Time
	queue   chan sighting
	written *lru.Cache[string, time.Time] // hash → last write
}

func New(store Store, logger *slog.Logger, now func() time.Time) *Recorder {
	return &Recorder{store: store, logger: logger, now: now, queue: make(chan sighting, queueSize),
		written: lru.New[string, time.Time](tracked, 0, now)}
}

// Seen records a policy checked from its body just now: a first sight.
func (r *Recorder) Seen(hash, caller, label string, body []byte) {
	r.written.Put(hash, r.now())
	r.offer(sighting{hash: hash, caller: caller, label: label, body: body})
}

// Touch records a repeat use, at most once per touchEvery per hash.
func (r *Recorder) Touch(hash string) {
	if last, ok := r.written.Get(hash); ok && r.now().Sub(last) < touchEvery {
		return
	}
	r.written.Put(hash, r.now())
	r.offer(sighting{hash: hash})
}

func (r *Recorder) offer(s sighting) {
	select {
	case r.queue <- s:
	default:
		r.logger.Warn("inline policy sighting dropped: queue full", "hash", s.hash)
	}
}

// Run writes sightings until ctx ends.
func (r *Recorder) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case s := <-r.queue:
			r.write(ctx, s)
		}
	}
}

func (r *Recorder) write(ctx context.Context, s sighting) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	var err error
	if s.body != nil {
		err = r.store.SeenInline(ctx, s.hash, s.caller, s.label, s.body)
	} else {
		err = r.store.TouchInline(ctx, s.hash)
	}
	if err != nil {
		r.logger.Warn("inline policy sighting not written", "hash", s.hash, "err", err)
	}
}
