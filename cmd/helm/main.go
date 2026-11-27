// Command helm is the internal model router: the one service that talks to
// model providers on behalf of oboe-backend and, later, the market.
// Design: notshekhar/docs/helm.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/notshekhar/helm/internal/config"
)

type command struct {
	name    string
	summary string
	run     func(args []string) error
}

// commands is the one table of subcommands; usage is generated from it.
var commands = []command{
	{"start", "set up what's missing and run helm (the easy way)", runStart},
	{"serve", "run the API and admin listeners (production: env only, no setup)", runServe},
	{"migrate", "apply pending database migrations", runMigrate},
	{"caller-secret", "<id>: make a new caller secret and its hash", runCallerSecret},
	{"admin", "create-owner | reset-owner | rotate-kek", runAdmin},
	{"catalog", "fetch <out.json.gz>: write a fresh models.dev snapshot", runCatalog},
	{"version", "print the version", runVersion},
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "helm:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if err := loadEnvFile(); err != nil {
		return err
	}
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		printUsage()
		return nil
	}
	for _, c := range commands {
		if c.name == args[0] {
			return c.run(args[1:])
		}
	}
	printUsage()
	return fmt.Errorf("unknown command %q", args[0])
}

// loadEnvFile reads ~/.helm/.env (or $HELM_HOME/.env) for every command;
// a variable already in the environment wins.
func loadEnvFile() error {
	home, err := config.Home(os.Getenv)
	if err != nil {
		return err
	}
	return config.LoadEnvFile(filepath.Join(home, ".env"))
}

func printUsage() {
	fmt.Fprintln(os.Stderr, "usage: helm <command>")
	fmt.Fprintln(os.Stderr)
	for _, c := range commands {
		fmt.Fprintf(os.Stderr, "  %-14s %s\n", c.name, c.summary)
	}
}
