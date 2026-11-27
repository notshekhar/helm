package route

import (
	"testing"
	"time"

	"github.com/notshekhar/helm/internal/policy"
)

func TestDryRunShowsOrderStateAndDrops(t *testing.T) {
	r, _ := newTestRouter(&fakeModels{})
	r.health.RateLimited("acme/chat-1@a", time.Minute)
	draft, err := policy.Parse([]byte(`{"name":"draft","models":["*"],"rules":[{"name":"b-first","match":{},"endpoints":["b","*"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	run, err := r.DryRun(draft, DryRunRequest{Caller: "oboe", Tenant: "oboe:1", Model: "acme/chat-1"})
	if err != nil {
		t.Fatal(err)
	}
	if run.Rule != "b-first" || len(run.Candidates) != 2 || run.Candidates[0].Upstream != "b" {
		t.Fatalf("oboe's ceiling allows a and b, b first: %+v", run)
	}
	if run.Candidates[1].State != "cooling_down" {
		t.Errorf("a is rate limited: %+v", run.Candidates[1])
	}
	if len(run.Dropped) != 1 || run.Dropped[0].By != "ceiling" {
		t.Errorf("c is outside the ceiling: %+v", run.Dropped)
	}

	r.ResetHealth("acme/chat-1@a")
	for _, h := range r.Health() {
		if h.State != "healthy" {
			t.Errorf("after reset: %+v", h)
		}
	}
}

func TestDryRunRefusesAnInvalidDraft(t *testing.T) {
	r, _ := newTestRouter(&fakeModels{})
	draft, _ := policy.Parse([]byte(`{"name":"draft","models":["nobody/*"]}`))
	if _, err := r.DryRun(draft, DryRunRequest{Caller: "oboe", Tenant: "oboe:1", Model: "acme/chat-1"}); err == nil {
		t.Fatal("a draft matching no model must be refused")
	}
}
