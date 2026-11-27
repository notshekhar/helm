package postgres

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"
)

// A missing database is created once; after that it's left alone.
func TestEnsureDatabase(t *testing.T) {
	base := os.Getenv("HELM_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("HELM_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("helm_ensure_%d", time.Now().UnixNano())
	u.Path = "/" + name
	t.Cleanup(func() {
		if db, err := Open(ctx, base); err == nil {
			db.pool.Exec(ctx, "drop database if exists "+name)
			db.Close()
		}
	})

	for i, want := range []bool{true, false} {
		created, err := EnsureDatabase(ctx, u.String())
		if err != nil {
			t.Fatal(err)
		}
		if created != want {
			t.Fatalf("call %d: created = %v, want %v", i+1, created, want)
		}
	}
}
