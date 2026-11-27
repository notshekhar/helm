// Package health remembers how each endpoint has been doing, in memory:
// cooldowns after rate limits, and a circuit breaker for endpoints that
// keep failing (docs/helm/routing.md#health). It only removes endpoints
// from consideration; it never reorders them.
package health

import (
	"sync"
	"time"
)

// The numbers in routing.md#health.
const (
	window         = 60 * time.Second // failures are counted over this
	tripFailures   = 5                // at least this many in the window…
	tripErrorRate  = 0.5              // …and at least this share of outcomes
	firstOpen      = 30 * time.Second
	maxOpen        = 5 * time.Minute
	firstCooldown  = 30 * time.Second // a 429 without Retry-After
	maxCooldown    = 10 * time.Minute
	overloadedWait = 30 * time.Second
)

// State is what routing may do with an endpoint right now.
type State int

const (
	Healthy     State = iota
	CoolingDown       // rate limited or overloaded; Until says when it ends
	Open              // circuit open: failing too often
	HalfOpen          // open period over: one probe request may go
)

var stateNames = [...]string{Healthy: "healthy", CoolingDown: "cooling_down", Open: "open", HalfOpen: "half_open"}

func (s State) String() string { return stateNames[s] }

// Tracker holds every endpoint's state. Safe for concurrent use.
type Tracker struct {
	now func() time.Time
	mu  sync.Mutex
	eps map[string]*endpoint
}

type endpoint struct {
	outcomes  []outcome // within window
	openUntil time.Time // zero: circuit closed
	openFor   time.Duration
	probing   bool // the half-open probe is in flight
	coolUntil time.Time
	coolFor   time.Duration
	ttft      time.Duration // moving average
	ttftAt    time.Time     // last measurement
}

type outcome struct {
	at     time.Time
	failed bool
}

// New returns a Tracker on the given clock (time.Now outside tests).
func New(now func() time.Time) *Tracker {
	return &Tracker{now: now, eps: map[string]*endpoint{}}
}

func (t *Tracker) get(id string) *endpoint {
	e, ok := t.eps[id]
	if !ok {
		e = &endpoint{}
		t.eps[id] = e
	}
	return e
}

// State reports an endpoint's state and, when cooling down, until when.
// It changes nothing; Claim takes the half-open probe.
func (t *Tracker) State(id string) (State, time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.get(id).state(t.now())
}

func (e *endpoint) state(now time.Time) (State, time.Time) {
	switch {
	case !e.openUntil.IsZero() && now.Before(e.openUntil):
		return Open, time.Time{}
	case !e.openUntil.IsZero() && e.probing:
		return Open, time.Time{} // someone else's probe is out
	case !e.openUntil.IsZero():
		return HalfOpen, time.Time{}
	case now.Before(e.coolUntil):
		return CoolingDown, e.coolUntil
	}
	return Healthy, time.Time{}
}

// Claim is called right before an attempt. It fails only when the
// endpoint is half-open and its one probe is already out.
func (t *Tracker) Claim(id string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	e := t.get(id)
	state, _ := e.state(t.now())
	if state == Open {
		return false
	}
	if state == HalfOpen {
		e.probing = true
	}
	return true
}

// Release gives back a claim whose attempt neither succeeded nor failed
// (the caller left).
func (t *Tracker) Release(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.get(id).probing = false
}

// Reset forgets everything about an endpoint: an operator who fixed the
// cause brings it back now, not when its cooldown or circuit runs out.
func (t *Tracker) Reset(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.eps, id)
}
