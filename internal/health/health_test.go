package health

import (
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time           { return c.t }
func (c *clock) advance(d time.Duration)  { c.t = c.t.Add(d) }
func newTracker() (*Tracker, *clock)      { c := &clock{t: time.Unix(1000, 0)}; return New(c.now), c }
func stateOf(t *Tracker, id string) State { s, _ := t.State(id); return s }

func TestRetryAfterCoolsDownThenRecovers(t *testing.T) {
	tr, clk := newTracker()
	tr.RateLimited("ep", 20*time.Second)
	if s, until := tr.State("ep"); s != CoolingDown || until != clk.t.Add(20*time.Second) {
		t.Fatalf("got %v until %v", s, until)
	}
	clk.advance(20 * time.Second)
	if stateOf(tr, "ep") != Healthy {
		t.Error("usable again once Retry-After has passed")
	}
}

func TestCooldownWithoutRetryAfterDoubles(t *testing.T) {
	tr, clk := newTracker()
	var waits []time.Duration
	for range 6 {
		start := clk.t
		tr.RateLimited("ep", 0)
		_, until := tr.State("ep")
		waits = append(waits, until.Sub(start))
		clk.advance(until.Sub(start))
	}
	want := []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 10 * time.Minute}
	for i := range want {
		if waits[i] != want[i] {
			t.Fatalf("waits %v, want %v", waits, want)
		}
	}
	tr.Succeeded("ep")
	tr.RateLimited("ep", 0)
	if _, until := tr.State("ep"); until.Sub(clk.t) != 30*time.Second {
		t.Error("a success resets the doubling")
	}
}

func TestCircuitOpensHalfOpensCloses(t *testing.T) {
	tr, clk := newTracker()
	for range 4 {
		tr.Failed("ep")
	}
	if stateOf(tr, "ep") != Healthy {
		t.Fatal("four failures don't trip it")
	}
	tr.Failed("ep")
	if stateOf(tr, "ep") != Open || tr.Claim("ep") {
		t.Fatal("the fifth does, and an open circuit can't be claimed")
	}

	clk.advance(30 * time.Second)
	if stateOf(tr, "ep") != HalfOpen || !tr.Claim("ep") {
		t.Fatal("after 30s one probe may go")
	}
	if tr.Claim("ep") {
		t.Fatal("only one probe at a time")
	}
	tr.Succeeded("ep")
	if stateOf(tr, "ep") != Healthy {
		t.Error("a good probe closes the circuit")
	}
}

func TestFailedProbeReopensForLonger(t *testing.T) {
	tr, clk := newTracker()
	tr.Broken("ep")
	clk.advance(30 * time.Second)
	tr.Claim("ep")
	tr.Failed("ep")
	clk.advance(59 * time.Second)
	if stateOf(tr, "ep") != Open {
		t.Error("reopened for 60s, not 30s")
	}
	clk.advance(time.Second)
	if stateOf(tr, "ep") != HalfOpen {
		t.Error("half-open after 60s")
	}
}

func TestMostlySucceedingDoesntTrip(t *testing.T) {
	tr, _ := newTracker()
	for range 6 {
		tr.Succeeded("ep")
	}
	for range 5 {
		tr.Failed("ep")
	}
	if stateOf(tr, "ep") != Healthy {
		t.Error("5 failures among 11 outcomes is under 50%")
	}
}

func TestOldFailuresAgeOut(t *testing.T) {
	tr, clk := newTracker()
	for range 4 {
		tr.Failed("ep")
	}
	clk.advance(61 * time.Second)
	tr.Failed("ep")
	if stateOf(tr, "ep") != Healthy {
		t.Error("failures more than 60s old don't count")
	}
}

func TestReleasedProbeCanBeTakenAgain(t *testing.T) {
	tr, clk := newTracker()
	tr.Broken("ep")
	clk.advance(30 * time.Second)
	tr.Claim("ep")
	tr.Release("ep")
	if !tr.Claim("ep") {
		t.Error("a probe whose caller left must free the slot")
	}
}

func TestTTFT(t *testing.T) {
	tr, clk := newTracker()
	if _, known := tr.TTFT("ep"); known {
		t.Fatal("unmeasured")
	}
	tr.ObserveTTFT("ep", time.Second)
	tr.ObserveTTFT("ep", 2*time.Second)
	if d, _ := tr.TTFT("ep"); d != 1200*time.Millisecond {
		t.Errorf("moving average: %v", d)
	}
	clk.advance(16 * time.Minute)
	if _, known := tr.TTFT("ep"); known {
		t.Error("15 minutes old says nothing about now")
	}
}
