package postgres

import (
	"context"
	"os"
	"strings"
	"testing"
)

// openTestDB connects to a throwaway database named by HELM_TEST_DATABASE_URL
// and wipes it. Never point this at a database you care about.
func openTestDB(t testing.TB) *DB {
	t.Helper()
	url := os.Getenv("HELM_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("HELM_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if _, err := db.pool.Exec(ctx, "drop schema public cascade; create schema public"); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestMigrateAgainstPostgres(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	err := db.RequireMigrated(ctx)
	if err == nil || !strings.Contains(err.Error(), "helm migrate") {
		t.Fatalf("a fresh database must ask for `helm migrate`, got %v", err)
	}
	applied, err := db.Migrate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) == 0 {
		t.Fatal("nothing applied to a fresh database")
	}
	if err := db.RequireMigrated(ctx); err != nil {
		t.Fatalf("after migrate: %v", err)
	}
	again, err := db.Migrate(ctx)
	if err != nil || len(again) != 0 {
		t.Fatalf("second migrate must be a no-op, applied %v, err %v", again, err)
	}
}
