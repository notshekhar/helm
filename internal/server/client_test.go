package server

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// clientDir is @helm/client, which this test runs against a real helm.
const clientDir = "../../clients/ts"

// TestTypeScriptClient runs the real-helm tests in clients/ts — the AI
// SDK through @helm/client, and the OpenAI SDK over /v1/chat/completions,
// each two steps with a tool — against this server, routing to a
// fake upstream. It's the one test proving both sides of wire v1 agree on
// live traffic, not just on fixtures. Skipped without bun or the client's
// node_modules (`bun install` in clients/ts).
func TestTypeScriptClient(t *testing.T) {
	bun, err := exec.LookPath("bun")
	if err != nil {
		t.Skip("bun is not on PATH")
	}
	if _, err := os.Stat(clientDir + "/node_modules"); err != nil {
		t.Skip("clients/ts has no node_modules; run bun install there")
	}

	trackClientSources(t)

	upstream := httptest.NewServer(toolThenText{})
	t.Cleanup(upstream.Close)
	handler, secret := newModelServer(t, upstream.URL)
	helm := httptest.NewServer(handler)
	t.Cleanup(helm.Close)

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bun, "test", "test/real-helm") // both real-helm*.test.ts
	cmd.Dir = clientDir
	cmd.Env = append(os.Environ(), "HELM_URL="+helm.URL, "HELM_SECRET="+secret)
	out, err := cmd.CombinedOutput()
	// Every test ran (none skipped for want of HELM_URL), in both files.
	ran := bytes.Contains(out, []byte(" 0 fail")) && !bytes.Contains(out, []byte(" skip")) && bytes.Contains(out, []byte("across 2 files"))
	if err != nil || !ran {
		t.Fatalf("bun test: %v\n%s", err, out)
	}
}

// trackClientSources opens every file under clients/ts/src and test. Go
// caches a passing test by the files it opened; bun reads these, which Go
// can't see, so without this a TypeScript change would replay a stale pass.
func trackClientSources(t *testing.T) {
	for _, dir := range []string{"src", "test"} {
		err := filepath.WalkDir(clientDir+"/"+dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			_, err = os.ReadFile(path)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// toolThenText answers like a model that calls `search`, then answers
// once it has the tool's result.
type toolThenText struct{}

func (toolThenText) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	reply := toolReply
	if bytes.Contains(body, []byte(`"role":"tool"`)) {
		reply = textReply
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, line := range reply {
		fmt.Fprint(w, line)
	}
}
