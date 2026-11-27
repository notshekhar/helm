package policy

import (
	"embed"
	"fmt"
	"path"
)

//go:embed seed/*.json
var seedFiles embed.FS

// SeedBodies are the named policies helm ships with, as written. `helm
// migrate` saves them into an empty policies table; after that the
// database owns them.
func SeedBodies() ([][]byte, error) {
	files, err := seedFiles.ReadDir("seed")
	if err != nil {
		return nil, err
	}
	var out [][]byte
	for _, f := range files {
		data, err := seedFiles.ReadFile(path.Join("seed", f.Name()))
		if err != nil {
			return nil, err
		}
		out = append(out, data)
	}
	return out, nil
}

// Seeded is SeedBodies parsed, for tests and tools that run without a
// database.
func Seeded() ([]*Policy, error) {
	bodies, err := SeedBodies()
	if err != nil {
		return nil, err
	}
	out := make([]*Policy, 0, len(bodies))
	for i, body := range bodies {
		p, err := Parse(body)
		if err != nil {
			return nil, fmt.Errorf("seed policy %d: %w", i, err)
		}
		out = append(out, p)
	}
	return out, nil
}
