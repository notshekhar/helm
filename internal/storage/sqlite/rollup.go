package sqlite

import (
	"maps"
	"strconv"
	"time"

	"github.com/notshekhar/helm/internal/storage"
	"github.com/notshekhar/helm/internal/usage"
)

// The totals a batch adds, worked out in Go from the events really
// inserted; usage.go adds them to the stored rows.

type dayKey struct{ day, tenantPrefix, policy, model, upstream string }

type dayTotals struct {
	requests, attempts, input, output, cached, reasoning, cost int64
	errors                                                     map[string]int64 // by class
}

type minuteKey struct{ minute, upstream string }

type minuteTotals struct {
	attempts, errors int64
	ttft             map[string]int64 // bucket (as JSON keys it) → attempts
}

// rollUp groups events by day and by minute.
func rollUp(events []usage.Event) (map[dayKey]*dayTotals, map[minuteKey]*minuteTotals) {
	days, minutes := map[dayKey]*dayTotals{}, map[minuteKey]*minuteTotals{}
	for _, e := range events {
		addToDay(days, e)
		addToMinute(minutes, e)
	}
	return days, minutes
}

func addToDay(days map[dayKey]*dayTotals, e usage.Event) {
	k := dayKey{e.CreatedAt.UTC().Format(dayLayout), storage.TenantPrefix(e.Tenant), e.Policy, e.ServedModel, e.Upstream}
	d, ok := days[k]
	if !ok {
		d = &dayTotals{errors: map[string]int64{}}
		days[k] = d
	}
	if e.Final {
		d.requests++
	}
	d.attempts++
	d.input += e.InputTokens
	d.output += e.OutputTokens
	d.cached += e.CachedInputTokens
	d.reasoning += e.ReasoningTokens
	d.cost += e.CostMicroUSD
	if e.ErrorClass != "" {
		d.errors[e.ErrorClass]++
	}
}

func addToMinute(minutes map[minuteKey]*minuteTotals, e usage.Event) {
	k := minuteKey{stamp(e.CreatedAt.Truncate(time.Minute)), e.Upstream}
	m, ok := minutes[k]
	if !ok {
		m = &minuteTotals{ttft: map[string]int64{}}
		minutes[k] = m
	}
	m.attempts++
	if e.ErrorClass != "" {
		m.errors++
	}
	if e.TTFTMs > 0 {
		m.ttft[strconv.Itoa(storage.TTFTBucket(e.TTFTMs))]++
	}
}

// addCounts adds b's counts into a copy of a.
func addCounts(a, b map[string]int64) map[string]int64 {
	out := maps.Clone(a)
	if out == nil {
		out = map[string]int64{}
	}
	for k, n := range b {
		out[k] += n
	}
	return out
}
