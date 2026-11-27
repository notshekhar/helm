package main

// The storage adapters this binary can open, each registering its URL
// schemes (internal/storage). Add a line here to ship another.
import (
	_ "github.com/notshekhar/helm/internal/storage/postgres"
	_ "github.com/notshekhar/helm/internal/storage/sqlite"
)
