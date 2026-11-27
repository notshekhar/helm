package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"

	"github.com/notshekhar/helm/internal/catalog"
)

// runCatalog handles `helm catalog fetch <out.json.gz>`: download models.dev
// and write a trimmed snapshot — used to refresh the embedded one.
func runCatalog(args []string) error {
	if len(args) != 2 || args[0] != "fetch" {
		return errors.New("usage: helm catalog fetch <out.json.gz>")
	}
	raw, err := catalog.Fetch(context.Background(), http.DefaultClient, catalog.ModelsDevURL)
	if err != nil {
		return err
	}
	f, err := os.Create(args[1])
	if err != nil {
		return err
	}
	if err := catalog.WriteSnapshot(f, raw); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	fmt.Printf("wrote %s: %d providers, %d models\n", args[1], len(raw), raw.ModelCount())
	return nil
}
