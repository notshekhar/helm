package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/notshekhar/helm/internal/config"
	"github.com/notshekhar/helm/internal/operator"
	"github.com/notshekhar/helm/internal/storage"
)

// defaultOwnerEmail is the first owner's sign-in when HELM_OWNER_EMAIL
// isn't set; it only needs to look like an address.
const defaultOwnerEmail = "admin@helm.local"

// runStart is the one command to run helm on a machine: it fills in what
// isn't set (a local Postgres, or SQLite when none answers; ~/.helm for the
// cache and the key-encryption key), creates and migrates the database, prints the setup link on a
// first run, and serves. Everything else is set on the dashboard.
func runStart(args []string) error {
	home, err := prepareHome()
	if err != nil {
		return err
	}
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))
	db, err := openDatabase(ctx, cfg, true, logger)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := migrateAndSeed(ctx, db, false); err != nil {
		return err
	}
	setup, err := firstOwnerLink(ctx, db)
	if err != nil {
		return err
	}
	return serve(ctx, db, cfg, logger, func() { printBanner(cfg, home, setup) })
}

// prepareHome makes ~/.helm and points the catalog cache and the
// key-encryption key there, unless the environment already says.
func prepareHome() (string, error) {
	home, err := config.Home(os.Getenv)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return "", err
	}
	setDefault("HELM_DATA_DIR", home)
	if os.Getenv("HELM_KEK") == "" {
		kek, err := ensureKEK(home)
		if err != nil {
			return "", err
		}
		os.Setenv("HELM_KEK", kek)
	}
	return home, nil
}

func setDefault(key, value string) {
	if os.Getenv(key) == "" {
		os.Setenv(key, value)
	}
}

// firstOwnerLink is a fresh setup token for the first owner while nobody
// has set up yet, and "" after.
func firstOwnerLink(ctx context.Context, db storage.Store) (string, error) {
	token, err := inviteOwner(ctx, db, ownerEmail(), false)
	if errors.Is(err, operator.ErrOwnerExists) {
		return "", nil
	}
	return token, err
}

func ownerEmail() string {
	if email := os.Getenv("HELM_OWNER_EMAIL"); email != "" {
		return email
	}
	return defaultOwnerEmail
}

func printBanner(cfg config.Config, home, setupToken string) {
	dashboard := "http://" + cfg.AdminAddr + "/dashboard/"
	fmt.Printf("\nhelm is running\n  API        http://%s\n  dashboard  %s\n  settings   %s\n",
		cfg.APIAddr, dashboard, filepath.Join(home, ".env"))
	if setupToken != "" {
		fmt.Printf("\nfirst run: open this to set your password (you sign in as %s)\n  %s#/setup/%s\n", ownerEmail(), dashboard, setupToken)
	}
	fmt.Println()
}
