package health

import "time"

// Succeeded closes the circuit and forgets past cooldowns.
func (t *Tracker) Succeeded(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	e := t.get(id)
	e.note(t.now(), false)
	e.openUntil, e.openFor, e.probing = time.Time{}, 0, false
	e.coolFor = 0
}

// Failed counts a server, timeout or connect failure toward the circuit.
// A failed probe opens it again, for twice as long.
func (t *Tracker) Failed(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	e := t.get(id)
	e.note(now, true)
	if e.probing || e.tripped() {
		e.open(now)
	}
}

// Broken opens the circuit at once: the upstream refused our key.
func (t *Tracker) Broken(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.get(id).open(t.now())
}

// RateLimited cools the endpoint down until Retry-After, or for 30s
// doubling to 10m on repeat when the upstream didn't say.
func (t *Tracker) RateLimited(id string, retryAfter time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	e := t.get(id)
	wait := retryAfter
	if wait <= 0 {
		wait = grow(e.coolFor, firstCooldown, maxCooldown)
		e.coolFor = wait
	}
	e.coolUntil = t.now().Add(wait)
	e.probing = false
}

// Overloaded cools the endpoint down briefly.
func (t *Tracker) Overloaded(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	e := t.get(id)
	e.coolUntil = t.now().Add(overloadedWait)
	e.probing = false
}

func (e *endpoint) note(now time.Time, failed bool) {
	keep := e.outcomes[:0]
	for _, o := range e.outcomes {
		if now.Sub(o.at) < window {
			keep = append(keep, o)
		}
	}
	e.outcomes = append(keep, outcome{at: now, failed: failed})
}

// tripped: enough failures, and they're most of what happened.
func (e *endpoint) tripped() bool {
	failures := 0
	for _, o := range e.outcomes {
		if o.failed {
			failures++
		}
	}
	return failures >= tripFailures && float64(failures) >= tripErrorRate*float64(len(e.outcomes))
}

func (e *endpoint) open(now time.Time) {
	e.openFor = grow(e.openFor, firstOpen, maxOpen)
	e.openUntil = now.Add(e.openFor)
	e.probing = false
}

// grow doubles last, starting at first and stopping at most.
func grow(last, first, most time.Duration) time.Duration {
	if last == 0 {
		return first
	}
	return min(last*2, most)
}
