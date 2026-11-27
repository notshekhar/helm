package postgres

import (
	"context"
	"strings"
	"testing"

	"github.com/notshekhar/helm/internal/audit"
)

// Postgres itself refuses to change history: triggers make the audit log
// and saved policy versions append-only, whatever SQL reaches them.
func TestHistoryIsAppendOnly(t *testing.T) {
	ctx := context.Background()
	db := migrated(t)
	if err := db.AppendAudit(ctx, audit.Entry{Action: "policy.update", Target: "policy:x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SavePolicy(ctx, "p", []byte(`{"name":"p","models":["*"]}`), "", ""); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"update audit_log set action = 'nothing'", "delete from audit_log",
		"update policies set note = 'edited'", "delete from policies",
	} {
		if _, err := db.pool.Exec(ctx, sql); err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Errorf("%s: %v", sql, err)
		}
	}
}
