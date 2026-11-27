package storagetest

import (
	"testing"
	"time"

	"github.com/notshekhar/helm/internal/storage"
	"github.com/notshekhar/helm/internal/usage"
)

func attempt(final bool, class string, cost int64) usage.Event {
	return usage.Event{ID: usage.NewID(time.Now()), RequestID: "r1", Attempt: 1, Final: final, Caller: "oboe",
		Tenant: "oboe:user:7", Policy: "oboe-chat", Model: "acme/m", ServedModel: "acme/m", Upstream: "gw",
		Endpoint: "acme/m@gw", UpstreamModel: "acme/m", Surface: "native", Status: "ok", ErrorClass: class,
		InputTokens: 100, OutputTokens: 10, CostMicroUSD: cost, DurationMs: 5, CreatedAt: time.Now().UTC()}
}

// insert runs the boot upkeep, then stores events.
func insert(t *testing.T, s storage.Store, events ...usage.Event) {
	t.Helper()
	must(t, s.Upkeep(ctx, time.Now()))
	must(t, s.InsertUsage(ctx, events))
}

// The writer replays a batch after a failure it can't see the end of; a
// replay must count nothing twice, in events or in totals.
func usageReplayCountsOnce(t *testing.T, s storage.Store) {
	batch := []usage.Event{attempt(false, "rate_limit", 7), attempt(true, "", 300)}
	insert(t, s, batch...)
	insert(t, s, batch...)
	if rows, _ := s.RecentUsage(ctx, storage.UsageFilter{}); len(rows) != 2 {
		t.Errorf("%d events after a replay, want 2", len(rows))
	}
	today := time.Now().UTC()
	days, err := s.UsageDays(ctx, today.AddDate(0, 0, -1), today)
	must(t, err)
	if len(days) != 1 || days[0].Requests != 1 || days[0].Attempts != 2 || days[0].InputTokens != 200 || days[0].CostMicroUSD != 307 {
		t.Fatalf("daily totals: %+v", days)
	}
	if d := days[0]; d.TenantPrefix != "oboe" || d.Policy != "oboe-chat" || d.Upstream != "gw" {
		t.Errorf("daily keys: %+v", d)
	}
	if spend, _ := s.SpendSince(ctx, today.AddDate(0, 0, -1)); len(spend) != 1 || spend[0].CostMicroUSD != 307 {
		t.Errorf("spend: %+v", spend)
	}
}

// Per-minute totals count each attempt once and give TTFT quantiles by
// bucket; upkeep drops them after a week.
func usageLiveTotals(t *testing.T, s storage.Store) {
	var batch []usage.Event
	for i, ms := range []int64{150, 150, 150, 150, 150, 150, 150, 150, 150, 2500} { // nine fast, one slow
		e := attempt(true, "", 1)
		e.TTFTMs = ms
		if i == 9 {
			e.ErrorClass = "server"
		}
		batch = append(batch, e)
	}
	insert(t, s, batch...)
	insert(t, s, batch...)
	now := time.Now()
	live, err := s.UsageLive(ctx, now.Add(-5*time.Minute), now)
	must(t, err)
	if len(live) != 1 || live[0].Attempts != 10 || live[0].Errors != 1 || live[0].PerMinute != 2 {
		t.Fatalf("counts (a replay must not add): %+v", live)
	}
	if live[0].P50ms != 200 || live[0].P95ms != 3000 {
		t.Errorf("p50 should be the 100–200 ms bucket, p95 the 2–3 s one: %+v", live[0])
	}
	must(t, s.Upkeep(ctx, now.Add(8*24*time.Hour)))
	if live, _ := s.UsageLive(ctx, now.Add(-time.Hour), now); len(live) != 0 {
		t.Errorf("week-old minutes still read: %+v", live)
	}
}

// Each filter narrows; a tenant filter is a literal prefix, so "_" and
// "%" match only themselves; a page holds at most MaxUsageRows.
func usageFilters(t *testing.T, s storage.Store) {
	odd := attempt(true, "", 1)
	odd.Tenant = "oboeXuser"
	insert(t, s, attempt(false, "rate_limit", 7), attempt(true, "", 300), odd)
	if rows, _ := s.RecentUsage(ctx, storage.UsageFilter{Tenant: "oboe:"}); len(rows) != 2 {
		t.Errorf("tenant prefix: %d rows", len(rows))
	}
	if rows, _ := s.RecentUsage(ctx, storage.UsageFilter{Tenant: "oboe_user"}); len(rows) != 0 {
		t.Errorf("_ matched any character: %+v", rows)
	}
	if rows, _ := s.RecentUsage(ctx, storage.UsageFilter{Tenant: "oboeX", Upstream: "gw", Model: "acme/m", Status: "ok"}); len(rows) != 1 {
		t.Errorf("every filter at once: %+v", rows)
	}
	if rows, _ := s.RecentUsage(ctx, storage.UsageFilter{Limit: 1}); len(rows) != 1 {
		t.Errorf("limit: %d rows", len(rows))
	}
	if rows, _ := s.RecentUsage(ctx, storage.UsageFilter{Tenant: "market"}); len(rows) != 0 {
		t.Errorf("another tenant's rows: %+v", rows)
	}
}
