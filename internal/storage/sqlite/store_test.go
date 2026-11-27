package sqlite

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/notshekhar/helm/internal/audit"
	"github.com/notshekhar/helm/internal/storage"
)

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
		if _, err := db.sql.ExecContext(ctx, sql); err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Errorf("%s: %v", sql, err)
		}
	}
}

// A missing file is made only when asked, the way Postgres's database is.
func TestOpenMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "helm.db")
	if _, err := Open(context.Background(), path, false); err == nil {
		t.Fatal("opened a file that doesn't exist")
	}
	db, err := Open(context.Background(), path, true)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
}

// The registry hands sqlite:// URLs here, with ~ meaning the home folder.
func TestOpenByURL(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s, err := storage.Open(context.Background(), "sqlite://~/.helm/helm.db", storage.Options{Create: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.Open(context.Background(), "sqlite://", storage.Options{}); err == nil {
		t.Error("an empty path was accepted")
	}
}
