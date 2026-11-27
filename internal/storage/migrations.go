package storage

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"
)

// Every adapter keeps its own schema as numbered SQL files; these rules
// for reading them are shared.

// Migration is one numbered SQL file of an adapter, e.g.
// migrations/0001_init.sql.
type Migration struct {
	Version int
	Name    string
	SQL     string
}

var migrationName = regexp.MustCompile(`^(\d{4})_[a-z0-9_]+\.sql$`)

// LoadMigrations reads every migrations/*.sql in fsys, in order. Versions must start at 1
// and have no gaps, so a missing file is caught at build time, not in prod.
func LoadMigrations(fsys fs.FS) ([]Migration, error) {
	files, err := fs.Glob(fsys, "migrations/*.sql")
	if err != nil {
		return nil, err
	}
	var all []Migration
	for _, file := range files {
		m, err := readMigration(fsys, file)
		if err != nil {
			return nil, err
		}
		all = append(all, m)
	}
	slices.SortFunc(all, func(a, b Migration) int { return a.Version - b.Version })
	for i, m := range all {
		if m.Version != i+1 {
			return nil, fmt.Errorf("migrations: expected version %04d, found %s", i+1, m.Name)
		}
	}
	return all, nil
}

func readMigration(fsys fs.FS, file string) (Migration, error) {
	name := path.Base(file)
	match := migrationName.FindStringSubmatch(name)
	if match == nil {
		return Migration{}, fmt.Errorf("migrations: %s: want NNNN_lower_snake.sql", name)
	}
	version, _ := strconv.Atoi(match[1])
	body, err := fs.ReadFile(fsys, file)
	if err != nil {
		return Migration{}, err
	}
	return Migration{Version: version, Name: name, SQL: string(body)}, nil
}
