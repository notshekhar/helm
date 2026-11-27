package catalog

import (
	"bytes"
	_ "embed"
)

// The models.dev snapshot built into the binary, so helm can boot with no
// network at all. Update it with `helm catalog fetch internal/catalog/data/models.dev.json.gz`.
//
//go:embed data/models.dev.json.gz
var embeddedSnapshot []byte

// Embedded returns the snapshot built into the binary.
func Embedded() (Raw, error) {
	return ReadSnapshot(bytes.NewReader(embeddedSnapshot))
}
