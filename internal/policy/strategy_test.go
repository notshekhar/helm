package policy

import (
	"testing"
	"time"
)

type fakeStats struct {
	ttft map[string]time.Duration
	load map[string]float64
	rand float64
}

func (f fakeStats) TTFT(ep string) (time.Duration, bool) { d, ok := f.ttft[ep]; return d, ok }
func (f fakeStats) Load(up string) float64               { return f.load[up] }
func (f fakeStats) Rand() float64                        { return f.rand }

func strategyPlan(t *testing.T, rule string, stats Stats) string {
	t.Helper()
	p := mustParse(t, `{"name":"t","models":["*"],"rules":[`+rule+`]}`)
	return upstreamsOf(plan(t, p, everything, Request{Model: "anthropic/claude-sonnet-4-5", Stats: stats, Needs: Needs{InputTokens: 100}}).Candidates)
}

func TestWeighted(t *testing.T) {
	rule := `{"name":"r","match":{},"strategy":"weighted","weights":{"vercel":3,"openrouter":1}}`
	// vercel holds [0, 0.75) of the draw, openrouter [0.75, 1); prox has no weight and goes last.
	if got := strategyPlan(t, rule, fakeStats{rand: 0.5}); got != "vercel,openrouter,prox" {
		t.Errorf("draw 0.5: %s", got)
	}
	if got := strategyPlan(t, rule, fakeStats{rand: 0.8}); got != "openrouter,vercel,prox" {
		t.Errorf("draw 0.8: %s", got)
	}
}

func TestFastestProbesTheUnmeasured(t *testing.T) {
	stats := fakeStats{ttft: map[string]time.Duration{
		"anthropic/claude-sonnet-4-5@vercel":     900 * time.Millisecond,
		"anthropic/claude-sonnet-4-5@openrouter": 300 * time.Millisecond,
	}}
	if got := strategyPlan(t, `{"name":"r","match":{},"strategy":"fastest"}`, stats); got != "prox,openrouter,vercel" {
		t.Errorf("got %s", got)
	}
}

func TestLeastUsed(t *testing.T) {
	stats := fakeStats{load: map[string]float64{"vercel": 0.9, "openrouter": 0.1, "prox": 0.5}}
	if got := strategyPlan(t, `{"name":"r","match":{},"strategy":"least-used"}`, stats); got != "openrouter,prox,vercel" {
		t.Errorf("got %s", got)
	}
}

func TestLiveStrategiesWithoutStatsKeepRuleOrder(t *testing.T) {
	if got := strategyPlan(t, `{"name":"r","match":{},"strategy":"fastest","endpoints":["openrouter","*"]}`, nil); got != "openrouter,vercel,prox" {
		t.Errorf("got %s", got)
	}
}
