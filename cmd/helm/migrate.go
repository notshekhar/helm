package main

import (
	"context"
	"fmt"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/policy"
	"github.com/notshekhar/helm/internal/storage"
	"github.com/notshekhar/helm/internal/upstream"
)

func runMigrate(args []string) error {
	ctx := context.Background()
	db, err := openForCommand(ctx)
	if err != nil {
		return err
	}
	defer db.Close()
	return migrateAndSeed(ctx, db, true)
}

// migrateAndSeed brings the schema up to date and fills empty config
// tables. verbose says so even when there was nothing to do.
func migrateAndSeed(ctx context.Context, db storage.Store, verbose bool) error {
	applied, err := db.Migrate(ctx)
	for _, name := range applied {
		fmt.Println("applied", name)
	}
	if err != nil {
		return err
	}
	if len(applied) == 0 && verbose {
		fmt.Println("database is up to date")
	}
	return seed(ctx, db)
}

// seed fills each empty config table with what helm ships: oboe's
// upstreams, the three callers' ceilings and the named policies. A table
// an operator has already filled is never touched.
func seed(ctx context.Context, db storage.Store) error {
	ups, err := upstream.DefaultSeed()
	if err != nil {
		return err
	}
	ceilings, err := caller.DefaultCeilings()
	if err != nil {
		return err
	}
	policies, err := policy.SeedBodies()
	if err != nil {
		return err
	}
	seeds := []struct {
		what  string
		write func() (int, error)
	}{
		{"upstreams", func() (int, error) { return db.SeedUpstreams(ctx, ups) }},
		{"callers", func() (int, error) { return db.SeedCallers(ctx, ceilings) }},
		{"policies", func() (int, error) { return db.SeedPolicies(ctx, policies) }},
	}
	for _, s := range seeds {
		n, err := s.write()
		if err != nil {
			return fmt.Errorf("seed %s: %w", s.what, err)
		}
		if n > 0 {
			fmt.Printf("seeded %d %s\n", n, s.what)
		}
	}
	return nil
}
