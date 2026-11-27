package route

import (
	"context"
	"sync"
	"testing"

	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/usage"
)

type sink struct {
	mu     sync.Mutex
	events []usage.Event
}

func (s *sink) Emit(e usage.Event) { s.mu.Lock(); s.events = append(s.events, e); s.mu.Unlock() }

func withSink(r *Router) *sink {
	s := &sink{}
	r.Usage = s
	return s
}

func i64(n int64) *int64 { return &n }

var paidFinish = provider.Finish{
	FinishReason: provider.FinishReason{Unified: provider.FinishStop},
	Usage: provider.Usage{
		InputTokens:  provider.InputTokens{Total: i64(1_000_000)},
		OutputTokens: provider.OutputTokens{Total: i64(1_000_000)},
		Raw:          map[string]any{"cost": 3.1},
	},
}

// One event per attempt, the failed one included; only the one that
// served is final and carries tokens.
func TestUsageEventPerAttempt(t *testing.T) {
	fakes := newFakes(map[string]script{"a": {err: rateLimited}, "b": {parts: []provider.StreamPart{provider.TextDelta{ID: "t", Delta: "hi"}, paidFinish}}})
	r, _ := newTestRouter(fakes)
	s := withSink(r)
	call := chatCall()
	call.RequestID, call.Surface = "req-1", "native"

	_, parts, err := r.Stream(context.Background(), call)
	if err != nil {
		t.Fatal(err)
	}
	drain(parts)

	if len(s.events) != 2 {
		t.Fatalf("want 2 events, got %d", len(s.events))
	}
	failed, served := s.events[0], s.events[1]
	if failed.Attempt != 1 || failed.Final || failed.Status != "error" || failed.ErrorClass != "rate_limit" || failed.Upstream != "a" {
		t.Errorf("failed attempt: %+v", failed)
	}
	if served.Attempt != 2 || !served.Final || served.Status != "ok" || served.Upstream != "b" || served.RequestID != "req-1" ||
		served.Policy != "default" || served.Tenant != "internal:me" {
		t.Errorf("served attempt: %+v", served)
	}
	// $1 in + $2 out per MTok in the fake catalog, a million of each.
	if served.InputTokens != 1_000_000 || served.CostMicroUSD != 3_000_000 || served.ReportedCostMicroUSD == nil || *served.ReportedCostMicroUSD != 3_100_000 {
		t.Errorf("tokens and costs: %+v", served)
	}
}

func TestEveryAttemptFailedLastIsFinal(t *testing.T) {
	fakes := newFakes(map[string]script{"a": {err: rateLimited}, "b": {err: serverError}, "c": {err: rateLimited}})
	r, _ := newTestRouter(fakes)
	s := withSink(r)
	r.Generate(context.Background(), chatCall())
	if len(s.events) != 3 || s.events[0].Final || s.events[1].Final || !s.events[2].Final {
		t.Fatalf("got %+v", s.events)
	}
}

// A stream the caller abandons still records what it cost, as cancelled.
func TestCancelledStreamIsRecorded(t *testing.T) {
	fakes := newFakes(map[string]script{"a": {parts: []provider.StreamPart{provider.TextDelta{ID: "t", Delta: "par"}}, hang: true}})
	r, _ := newTestRouter(fakes)
	s := withSink(r)
	ctx, cancel := context.WithCancel(context.Background())
	_, parts, err := r.Stream(ctx, chatCall())
	if err != nil {
		t.Fatal(err)
	}
	<-parts
	cancel()
	drain(parts)
	if len(s.events) != 1 || s.events[0].Status != "cancelled" || !s.events[0].Final {
		t.Fatalf("got %+v", s.events)
	}
}

func TestNoAttemptNoEvent(t *testing.T) {
	r, _ := newTestRouter(newFakes(map[string]script{}))
	s := withSink(r)
	call := chatCall()
	call.Model = "acme/nope"
	r.Generate(context.Background(), call)
	if len(s.events) != 0 {
		t.Errorf("nothing was sent upstream, so nothing to record: %+v", s.events)
	}
}
