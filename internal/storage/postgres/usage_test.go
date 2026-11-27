package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/notshekhar/helm/internal/usage"
)

func migratedDB(t testing.TB) *DB {
	t.Helper()
	db := migrated(t)
	if err := db.EnsurePartitions(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	return db
}

func attempt(id string, final bool, class string, cost int64) usage.Event {
	return usage.Event{ID: id, RequestID: "r1", Attempt: 1, Final: final, Caller: "oboe", Tenant: "oboe:user:7",
		Policy: "oboe-chat", Model: "acme/m", ServedModel: "acme/m", Upstream: "gw", Endpoint: "acme/m@gw",
		UpstreamModel: "acme/m", Surface: "native", Status: "ok", ErrorClass: class,
		InputTokens: 100, OutputTokens: 10, CostMicroUSD: cost, DurationMs: 5, CreatedAt: time.Now().UTC()}
}

type daily struct {
	requests, attempts, input, cost int64
	errors                          string
}

func readDaily(t *testing.T, db *DB) daily {
	t.Helper()
	var d daily
	err := db.pool.QueryRow(context.Background(), `
		select requests, attempts, input_tokens, cost_micro_usd, errors::text from usage_daily
		where tenant_prefix = 'oboe' and policy = 'oboe-chat'`).Scan(&d.requests, &d.attempts, &d.input, &d.cost, &d.errors)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// The daily rollup's errors-by-class map (jsonb) merges across batches and
// ignores a replay; storagetest checks the rest of the totals.
func TestDailyErrorsMerge(t *testing.T) {
	db := migratedDB(t)
	ctx := context.Background()
	failed := attempt(usage.NewID(time.Now()), false, "rate_limit", 7)
	served := attempt(usage.NewID(time.Now()), true, "", 300)
	batch := []usage.Event{failed, served}

	for range 2 {
		if err := db.InsertUsage(ctx, batch); err != nil {
			t.Fatal(err)
		}
	}
	var rows int
	db.pool.QueryRow(ctx, "select count(*) from usage_events").Scan(&rows)
	if rows != 2 {
		t.Errorf("%d rows after a replay, want 2", rows)
	}
	if d := readDaily(t, db); d.requests != 1 || d.attempts != 2 || d.input != 200 || d.cost != 307 || d.errors != `{"rate_limit": 1}` {
		t.Errorf("rollup %+v", d)
	}

	more := attempt(usage.NewID(time.Now()), false, "rate_limit", 0)
	server := attempt(usage.NewID(time.Now()), false, "server", 0)
	if err := db.InsertUsage(ctx, []usage.Event{more, server}); err != nil {
		t.Fatal(err)
	}
	if d := readDaily(t, db); d.attempts != 4 || d.errors != `{"server": 1, "rate_limit": 2}` {
		t.Errorf("error counts merge across batches: %+v", d)
	}
}

func TestEnsurePartitionsIsRepeatable(t *testing.T) {
	db := migratedDB(t)
	if err := db.EnsurePartitions(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	var n int
	db.pool.QueryRow(context.Background(), `select count(*) from pg_inherits
		where inhparent = 'usage_events'::regclass`).Scan(&n)
	if n != 3 {
		t.Errorf("want default + this month + next, got %d partitions", n)
	}
}
