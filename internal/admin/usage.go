package admin

import (
	"strconv"
	"time"

	"github.com/notshekhar/helm/internal/storage"
)

// summaryDays is how far back the usage summary looks by default.
const summaryDays = 30

func recentUsage(c *call) (any, error) {
	q := c.r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	rows, err := c.deps.Usage.RecentUsage(c.ctx, storage.UsageFilter{Tenant: q.Get("tenant"), Upstream: q.Get("upstream"),
		Model: q.Get("model"), Status: q.Get("status"), Limit: limit})
	return orEmpty(rows), err
}

// usageSummary is the daily rollups between from and to (YYYY-MM-DD,
// both included); the last 30 days when not given.
func usageSummary(c *call) (any, error) {
	to, err := day(c.r.URL.Query().Get("to"), c.deps.Now().UTC())
	if err != nil {
		return nil, err
	}
	from, err := day(c.r.URL.Query().Get("from"), to.AddDate(0, 0, -summaryDays))
	if err != nil {
		return nil, err
	}
	rows, err := c.deps.Usage.UsageDays(c.ctx, from, to)
	return orEmpty(rows), err
}

func day(s string, fallback time.Time) (time.Time, error) {
	if s == "" {
		return fallback, nil
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return t, badRequest("dates are YYYY-MM-DD, got %q", s)
	}
	return t, nil
}

// Windows the overview reports traffic over.
const (
	liveShort = 5 * time.Minute
	liveLong  = time.Hour
)

type liveBody struct {
	Last5m   []storage.UpstreamLive  `json:"last5m"`
	LastHour []storage.UpstreamLive  `json:"lastHour"`
	Today    []storage.UpstreamSpend `json:"today"`
	Month    []storage.UpstreamSpend `json:"month"`
}

// usageLive is the overview's numbers per upstream, all from rollups:
// traffic over the last 5 minutes and hour, spend today and this month.
func usageLive(c *call) (any, error) {
	now := c.deps.Now().UTC()
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	var b liveBody
	var err error
	if b.Last5m, err = c.deps.Usage.UsageLive(c.ctx, now.Add(-liveShort), now); err != nil {
		return nil, err
	}
	if b.LastHour, err = c.deps.Usage.UsageLive(c.ctx, now.Add(-liveLong), now); err != nil {
		return nil, err
	}
	if b.Today, err = c.deps.Usage.SpendSince(c.ctx, now.Truncate(24*time.Hour)); err != nil {
		return nil, err
	}
	if b.Month, err = c.deps.Usage.SpendSince(c.ctx, month); err != nil {
		return nil, err
	}
	return liveBody{orEmpty(b.Last5m), orEmpty(b.LastHour), orEmpty(b.Today), orEmpty(b.Month)}, nil
}
