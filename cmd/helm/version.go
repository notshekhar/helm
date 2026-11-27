package main

import (
	"fmt"
	"runtime"
)

// Set at release time: -ldflags "-X main.version=v0.1.0 -X main.commit=abc123".
var (
	version = "dev"
	commit  = "unknown"
)

func runVersion(args []string) error {
	fmt.Printf("helm %s (%s, %s)\n", version, commit, runtime.Version())
	return nil
}
