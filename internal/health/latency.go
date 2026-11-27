package health

import "time"

// ttftWeight is how much one new measurement moves the average: about the
// last ten requests count.
const ttftWeight = 0.2

// ttftFresh: an average older than this says little about now, so the
// endpoint counts as unmeasured (policies.md, strategy fastest).
const ttftFresh = 15 * time.Minute

// ObserveTTFT records one time to first token.
func (t *Tracker) ObserveTTFT(id string, d time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	e := t.get(id)
	if e.ttftAt.IsZero() || t.now().Sub(e.ttftAt) > ttftFresh {
		e.ttft = d
	} else {
		e.ttft = time.Duration(ttftWeight*float64(d) + (1-ttftWeight)*float64(e.ttft))
	}
	e.ttftAt = t.now()
}

// TTFT is an endpoint's recent average time to first token.
func (t *Tracker) TTFT(id string) (time.Duration, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	e := t.get(id)
	if e.ttftAt.IsZero() || t.now().Sub(e.ttftAt) > ttftFresh {
		return 0, false
	}
	return e.ttft, true
}
