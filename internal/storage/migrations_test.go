package storage

import (
	"testing"
	"testing/fstest"
)

func TestLoadMigrationsSortsByVersion(t *testing.T) {
	fsys := fstest.MapFS{
		"migrations/0002_second.sql": {Data: []byte("select 2")},
		"migrations/0001_first.sql":  {Data: []byte("select 1")},
	}
	all, err := LoadMigrations(fsys)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].Name != "0001_first.sql" || all[1].SQL != "select 2" {
		t.Fatalf("got %+v", all)
	}
}

func TestLoadMigrationsRejects(t *testing.T) {
	cases := map[string]fstest.MapFS{
		"gap": {
			"migrations/0001_a.sql": {Data: []byte("")},
			"migrations/0003_c.sql": {Data: []byte("")},
		},
		"duplicate version": {
			"migrations/0001_a.sql": {Data: []byte("")},
			"migrations/0001_b.sql": {Data: []byte("")},
		},
		"bad name": {
			"migrations/1_Init.sql": {Data: []byte("")},
		},
	}
	for name, fsys := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := LoadMigrations(fsys); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}
