package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/notshekhar/helm/internal/audit"
	"github.com/notshekhar/helm/internal/storage"
)

// `helm start` on a machine with nothing set up but a Postgres server: it
// creates the database, migrates, makes the key-encryption key, prints the
// owner's setup link, and serves — with no provider keys at all.
func TestStartFromNothing(t *testing.T) {
	base := os.Getenv("HELM_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("HELM_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	dbURL := missingDatabase(t, ctx, base)
	bin := buildHelm(t)
	home := t.TempDir()
	env := append(os.Environ(), "HELM_HOME="+home, "HELM_DATABASE_URL="+dbURL, "HELM_CATALOG_REFRESH=0",
		"HELM_API_ADDR=127.0.0.1:47370", "HELM_ADMIN_ADDR=127.0.0.1:47371",
		// none of the seeded upstreams' keys
		"OPENROUTER_API_KEY=", "AI_GATEWAY_API_KEY=", "GROQ_API_KEY=", "INCEPTION_API_KEY=")

	h := startHelm(t, bin, "start", env)
	printed(t, h, "#/setup/")
	if link := regexp.MustCompile(`http://127.0.0.1:47371/dashboard/#/setup/\S+`).FindString(h.log.String()); link == "" {
		t.Fatalf("no setup link in:\n%s", h.log.String())
	}
	resp, err := http.Get("http://127.0.0.1:47371/dashboard/")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("dashboard: %v %v", resp, err)
	}
	resp.Body.Close()
	if info, err := os.Stat(filepath.Join(home, "kek")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the key-encryption key: %v %v", info, err)
	}
	if !strings.Contains(h.log.String(), "upstream skipped") {
		t.Errorf("upstreams with no key should be named, not fail boot:\n%s", h.log.String())
	}
	h.stop(t)

	again := startHelm(t, bin, "start", env) // second run: the database is there
	again.stop(t)
}

// `helm start` with no database set and no Postgres answering: it falls
// back to a SQLite file in its home, and the second run finds it there.
func TestStartFallsBackToSQLite(t *testing.T) {
	if conn, err := net.DialTimeout("tcp", "localhost:5432", time.Second); err == nil {
		conn.Close()
		t.Skip("a Postgres is on localhost:5432; start would use it, and this test must not touch it")
	}
	bin := buildHelm(t)
	home := t.TempDir()
	env := append(os.Environ(), "HELM_HOME="+home, "HELM_DATABASE_URL=", "HELM_CATALOG_REFRESH=0",
		"HELM_API_ADDR=127.0.0.1:47372", "HELM_ADMIN_ADDR=127.0.0.1:47373",
		"OPENROUTER_API_KEY=", "AI_GATEWAY_API_KEY=", "GROQ_API_KEY=", "INCEPTION_API_KEY=")

	h := startHelm(t, bin, "start", env)
	printed(t, h, "#/setup/")
	if !strings.Contains(h.log.String(), "using SQLite") {
		t.Errorf("the fallback should say so:\n%s", h.log.String())
	}
	if _, err := os.Stat(filepath.Join(home, "helm.db")); err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get("http://127.0.0.1:47373/dashboard/")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("dashboard: %v %v", resp, err)
	}
	resp.Body.Close()
	h.stop(t)

	again := startHelm(t, bin, "start", env)
	printed(t, again, "#/setup/")
	again.stop(t)
	if n := ownerInvites(t, "sqlite://"+filepath.Join(home, "helm.db")); n != 2 {
		t.Errorf("%d owner invites in the file, want one per run: the second run didn't reuse it", n)
	}
}

// ownerInvites counts the first-owner links helm made in the database.
func ownerInvites(t *testing.T, url string) int {
	db, err := storage.Open(context.Background(), url, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	entries, err := db.ListAudit(context.Background(), audit.Filter{Action: "operator.owner.create"})
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

// missingDatabase is a URL naming a database the server doesn't have yet;
// it's dropped when the test ends.
func missingDatabase(t *testing.T, ctx context.Context, base string) string {
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("helm_start_%d", time.Now().UnixNano())
	u.Path = "/" + name
	t.Cleanup(func() { exec1(t, context.Background(), base, "drop database if exists "+name+" with (force)") })
	return u.String()
}

// printed waits until the helm's output contains want.
func printed(t *testing.T, h *helmProc, want string) {
	t.Helper()
	for range 50 {
		if strings.Contains(h.log.String(), want) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("never printed %q:\n%s", want, h.log.String())
}
