package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/notshekhar/helm/internal/storage"
	"github.com/notshekhar/helm/internal/storage/storagetest"
)

func TestConformance(t *testing.T) {
	storagetest.Run(t, func(t *testing.T) storage.Store { return migrated(t) })
}

// migrated is a fresh, migrated file in the test's temp dir.
func migrated(t *testing.T) *DB {
	t.Helper()
	db, err := Open(context.Background(), filepath.Join(t.TempDir(), "helm.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if _, err := db.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return db
}
