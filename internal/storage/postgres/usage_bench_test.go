package postgres

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/notshekhar/helm/internal/usage"
)

// BenchmarkInsertUsage is one 500-attempt batch with both rollups. Run
// with HELM_TEST_DATABASE_URL set.
func BenchmarkInsertUsage(b *testing.B) {
	db := migratedDB(b)
	ctx := context.Background()
	for b.Loop() {
		batch := make([]usage.Event, 500)
		for i := range batch {
			e := attempt(usage.NewID(time.Now()), true, "", 1)
			e.Upstream, e.TTFTMs, e.Tenant = fmt.Sprint("up", i%4), int64(100+i), fmt.Sprint("oboe:user:", i)
			batch[i] = e
		}
		if err := db.InsertUsage(ctx, batch); err != nil {
			b.Fatal(err)
		}
	}
}
