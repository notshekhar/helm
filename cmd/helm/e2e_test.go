package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Helpers for the tests that run the real helm binary.

func buildHelm(t *testing.T) string {
	bin := filepath.Join(t.TempDir(), "helm")
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return bin
}

// freshSchema recreates schema in the database at base and returns a URL
// whose connections use it.
func freshSchema(t *testing.T, ctx context.Context, base, schema string) string {
	exec1(t, ctx, base, "drop schema if exists "+schema+" cascade")
	exec1(t, ctx, base, "create schema "+schema)
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

func connect(t *testing.T, ctx context.Context, dbURL string) *pgx.Conn {
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	return conn
}

func exec1(t *testing.T, ctx context.Context, dbURL, sql string, args ...any) {
	if _, err := connect(t, ctx, dbURL).Exec(ctx, sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// helmEnv is the environment a test's helm runs in: its own HELM_HOME, so
// it never reads or writes the real ~/.helm.
func helmEnv(t *testing.T, dbURL string, env ...string) []string {
	return append(append(os.Environ(), "HELM_HOME="+t.TempDir(), "HELM_DATABASE_URL="+dbURL), env...)
}

func runHelm(t *testing.T, bin, dbURL string, env []string, args ...string) string {
	cmd := exec.Command(bin, args...)
	cmd.Env = helmEnv(t, dbURL, env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("helm %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func callerSecret(t *testing.T, bin string) (secret, entry string) {
	for _, line := range strings.Split(runHelm(t, bin, "", nil, "caller-secret", "oboe"), "\n") {
		fields := strings.Fields(line)
		switch {
		case strings.HasPrefix(line, "secret"):
			secret = fields[len(fields)-1]
		case strings.HasPrefix(line, "add to"):
			entry = fields[len(fields)-1]
		}
	}
	return secret, entry
}

// fakeUpstream: /vercel/* is rate limited, /openrouter/* streams "Hello".
// keys records the bearer key each request carried, by upstream.
func fakeUpstream(t *testing.T) (url string, keys *sync.Map) {
	keys = &sync.Map{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		upstream, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		keys.Store(upstream, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if strings.HasPrefix(r.URL.Path, "/vercel") {
			w.Header().Set("Retry-After", "30")
			http.Error(w, `{"error":{"message":"slow down"}}`, http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		chunk := `data: {"id":"r1","object":"chat.completion.chunk","created":1,"model":"m","choices":[%s]%s}` + "\n\n"
		fmt.Fprintf(w, chunk, `{"index":0,"delta":{"role":"assistant","content":"Hel"}}`, "")
		fmt.Fprintf(w, chunk, `{"index":0,"delta":{},"finish_reason":"stop"}`, "")
		fmt.Fprintf(w, chunk, "", `,"usage":{"prompt_tokens":12,"completion_tokens":3}`)
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv.URL, keys
}

func waitReady(t *testing.T, url string, log fmt.Stringer) {
	for range 100 {
		if res, err := http.Get(url); err == nil && res.StatusCode == 200 {
			res.Body.Close()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("serve never became ready:\n%s", log.String())
}

// helmProc is a running `helm serve` or `helm start`.
type helmProc struct {
	cmd *exec.Cmd
	log *output
}

// output collects a process's output; safe to read while it still writes.
type output struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.Write(p)
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.String()
}

// startServe runs serve on dbURL with env added, and waits until it's
// ready. It's killed when the test ends if stop wasn't reached.
func startServe(t *testing.T, bin, dbURL string, env ...string) *helmProc {
	t.Helper()
	return startHelm(t, bin, "serve", helmEnv(t, dbURL, append(env, "HELM_CATALOG_REFRESH=0")...))
}

// startHelm runs one long-lived helm command with exactly env and waits
// until its API answers /readyz.
func startHelm(t *testing.T, bin, command string, env []string) *helmProc {
	t.Helper()
	cmd := exec.Command(bin, command)
	cmd.Env = env
	h := &helmProc{cmd: cmd, log: &output{}}
	cmd.Stdout, cmd.Stderr = h.log, h.log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill() })
	for _, e := range env {
		if addr, ok := strings.CutPrefix(e, "HELM_API_ADDR="); ok {
			waitReady(t, "http://"+addr+"/readyz", h.log)
		}
	}
	return h
}

// stop sends SIGTERM and wants a clean exit.
func (h *helmProc) stop(t *testing.T) {
	t.Helper()
	h.cmd.Process.Signal(syscall.SIGTERM)
	if err := h.cmd.Wait(); err != nil {
		t.Fatalf("serve after SIGTERM: %v\n%s", err, h.log.String())
	}
}
