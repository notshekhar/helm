package storage

import (
	"context"
	"time"

	"github.com/notshekhar/helm/internal/usage"
)

// UsageStore keeps one event per attempt and answers the dashboard from
// totals kept up as events are written — never by adding up raw events
// (usage.md#rollups).
type UsageStore interface {
	InsertUsage(ctx context.Context, events []usage.Event) error
	UsageDays(ctx context.Context, from, to time.Time) ([]UsageDay, error)
	SpendSince(ctx context.Context, from time.Time) ([]UpstreamSpend, error)
	// RecentUsage lists the newest attempts matching f, at most
	// MaxUsageRows of them.
	RecentUsage(ctx context.Context, f UsageFilter) ([]UsageEvent, error)
	UsageLive(ctx context.Context, since, now time.Time) ([]UpstreamLive, error)
	// Upkeep runs daily and at boot: whatever the adapter needs to keep
	// usage storage healthy (Postgres makes partitions and prunes
	// per-minute totals).
	Upkeep(ctx context.Context, now time.Time) error
}

// MaxUsageRows caps one page of raw attempts.
const MaxUsageRows = 500

// UsageLimit is how many attempts a page asking for n gets.
func UsageLimit(n int) int { return pageSize(n, MaxUsageRows, MaxUsageRows) }

// UsageDay is one row of usage_daily.
type UsageDay struct {
	Day          time.Time `json:"day"`
	TenantPrefix string    `json:"tenantPrefix"`
	Policy       string    `json:"policy"`
	Model        string    `json:"model"`
	Upstream     string    `json:"upstream"`
	Requests     int64     `json:"requests"`
	Attempts     int64     `json:"attempts"`
	InputTokens  int64     `json:"inputTokens"`
	OutputTokens int64     `json:"outputTokens"`
	CostMicroUSD int64     `json:"costMicroUsd"`
}

// UpstreamSpend is one upstream's cost and requests since a day.
type UpstreamSpend struct {
	Upstream     string `json:"upstream"`
	Requests     int64  `json:"requests"`
	CostMicroUSD int64  `json:"costMicroUsd"`
}

// UsageFilter narrows the raw attempts; empty fields match everything.
type UsageFilter struct {
	Tenant   string // a prefix: "oboe" or "oboe:user:1"
	Upstream string
	Model    string
	Status   string
	Limit    int
}

// UsageEvent is one attempt as the dashboard lists it.
type UsageEvent struct {
	RequestID    string    `json:"requestId"`
	Attempt      int       `json:"attempt"`
	Final        bool      `json:"final"`
	Caller       string    `json:"caller"`
	Tenant       string    `json:"tenant"`
	Policy       string    `json:"policy"`
	Model        string    `json:"model"`
	Endpoint     string    `json:"endpoint"`
	Status       string    `json:"status"`
	ErrorClass   string    `json:"errorClass,omitzero"`
	InputTokens  int64     `json:"inputTokens"`
	OutputTokens int64     `json:"outputTokens"`
	CostMicroUSD int64     `json:"costMicroUsd"`
	ReportedCost *int64    `json:"reportedCostMicroUsd,omitzero"`
	TTFTms       *int      `json:"ttftMs,omitzero"`
	DurationMs   int       `json:"durationMs"`
	CreatedAt    time.Time `json:"createdAt"`
}

// UpstreamLive is one upstream's recent traffic, from usage_minute.
type UpstreamLive struct {
	Upstream  string  `json:"upstream"`
	Attempts  int64   `json:"attempts"`
	Errors    int64   `json:"errors"`
	PerMinute float64 `json:"perMinute"`
	// Time to first token, as the upper bound of the bucket the quantile
	// falls in (the last bucket reports its lower bound); 0 = no streams.
	P50ms int32 `json:"p50Ms,omitzero"`
	P95ms int32 `json:"p95Ms,omitzero"`
}
