package postgres

import (
	"testing"

	"github.com/notshekhar/helm/internal/storage"
)

// The shipped migrations must always load: a broken name or a gap would
// otherwise only show up when someone runs `helm migrate`.
func TestEmbeddedMigrationsLoad(t *testing.T) {
	all, err := storage.LoadMigrations(embedded)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) == 0 {
		t.Fatal("no embedded migrations")
	}
}
