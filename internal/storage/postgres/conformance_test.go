package postgres

import (
	"context"
	"testing"

	"github.com/notshekhar/helm/internal/storage"
	"github.com/notshekhar/helm/internal/storage/storagetest"
)

// The behaviour every adapter must have (internal/storage/storagetest);
// the rest of this package's tests are Postgres's own.
func TestConformance(t *testing.T) {
	storagetest.Run(t, func(t *testing.T) storage.Store { return migrated(t) })
}

func migrated(t testing.TB) *DB {
	t.Helper()
	db := openTestDB(t)
	if _, err := db.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return db
}
