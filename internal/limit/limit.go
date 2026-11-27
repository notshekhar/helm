// Package limit caps what helm sends each upstream: requests in flight,
// requests per minute and tokens per minute (routing.md#upstream-limits).
// Limits live on upstreams, never on tenants; products limit their users.
package limit

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/notshekhar/helm/internal/upstream"
)

// MaxWait is the longest a request waits for room before the endpoint is
// skipped as saturated. A var so tests needn't wait 2s.
var MaxWait = 2 * time.Second

// ErrSaturated: no room within MaxWait. Not a health failure.
var ErrSaturated = errors.New("upstream is at its limit")

// Release ends a request's hold, settling its token estimate against what
// it really used.
type Release func(usedTokens int)

// Limiter holds every upstream's counters. Safe for concurrent use.
type Limiter struct {
	now func() time.Time
	mu  sync.Mutex
	ups map[string]*upstreamState
}

type upstreamState struct {
	limits upstream.Limits // what this state was built for
	slots  chan struct{}   // nil = no concurrency limit
	rpm    *bucket         // nil = unlimited
	tpm    *bucket
}

// New returns a Limiter on the given clock.
func New(now func() time.Time) *Limiter {
	return &Limiter{now: now, ups: map[string]*upstreamState{}}
}

// Acquire waits for room on up for a request estimated at tokens.
func (l *Limiter) Acquire(ctx context.Context, up upstream.Upstream, tokens int) (Release, error) {
	if up.Limits == (upstream.Limits{}) {
		return func(int) {}, nil
	}
	s := l.state(up)
	deadline := time.NewTimer(MaxWait)
	defer deadline.Stop()
	if err := s.takeSlot(ctx, deadline.C); err != nil {
		return nil, err
	}
	if err := l.takeBudget(ctx, s, deadline.C, float64(tokens)); err != nil {
		s.giveSlot()
		return nil, err
	}
	return l.release(s, float64(tokens)), nil
}

// state returns up's counters, starting fresh when its limits changed.
func (l *Limiter) state(up upstream.Upstream) *upstreamState {
	l.mu.Lock()
	defer l.mu.Unlock()
	s, ok := l.ups[up.ID]
	if ok && s.limits == up.Limits {
		return s
	}
	now := l.now()
	s = &upstreamState{limits: up.Limits}
	if up.Limits.Concurrency > 0 {
		s.slots = make(chan struct{}, up.Limits.Concurrency)
	}
	if up.Limits.RPM > 0 {
		s.rpm = newBucket(up.Limits.RPM, now)
	}
	if up.Limits.TPM > 0 {
		s.tpm = newBucket(up.Limits.TPM, now)
	}
	l.ups[up.ID] = s
	return s
}

// Load is how full up's concurrency limit is, 0 to 1. An upstream without
// one counts as never busy.
func (l *Limiter) Load(id string) float64 {
	l.mu.Lock()
	s, ok := l.ups[id]
	l.mu.Unlock()
	if !ok || s.slots == nil {
		return 0
	}
	return float64(len(s.slots)) / float64(cap(s.slots))
}

func (s *upstreamState) takeSlot(ctx context.Context, deadline <-chan time.Time) error {
	if s.slots == nil {
		return nil
	}
	select {
	case s.slots <- struct{}{}:
		return nil
	case <-deadline:
		return ErrSaturated
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *upstreamState) giveSlot() {
	if s.slots != nil {
		<-s.slots
	}
}

// takeBudget reserves one request and the token estimate, then waits until
// both buckets are back in credit — unless that's past the deadline.
func (l *Limiter) takeBudget(ctx context.Context, s *upstreamState, deadline <-chan time.Time, tokens float64) error {
	l.mu.Lock()
	now := l.now()
	var wait time.Duration
	if s.rpm != nil {
		wait = max(wait, s.rpm.take(1, now))
	}
	if s.tpm != nil {
		wait = max(wait, s.tpm.take(tokens, now))
	}
	l.mu.Unlock()
	if wait == 0 {
		return nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-deadline:
	case <-ctx.Done():
	}
	l.giveBack(s, 1, tokens)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return ErrSaturated
}

func (l *Limiter) giveBack(s *upstreamState, requests, tokens float64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if s.rpm != nil {
		s.rpm.give(requests, now)
	}
	if s.tpm != nil {
		s.tpm.give(tokens, now)
	}
}

func (l *Limiter) release(s *upstreamState, estimated float64) Release {
	var once sync.Once
	return func(used int) {
		once.Do(func() {
			s.giveSlot()
			l.giveBack(s, 0, estimated-float64(used))
		})
	}
}
