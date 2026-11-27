package postgres

import "embed"

// embedded is this adapter's schema, read by storage.LoadMigrations.
//
//go:embed migrations/*.sql
var embedded embed.FS
