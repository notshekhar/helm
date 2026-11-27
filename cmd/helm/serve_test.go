package main

import (
	"bufio"
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/notshekhar/helm/internal/policy"
)

// TestServeEndToEnd runs the real binary: migrate, then serve against
// Postgres, with the seeded vercel upstream answering 429 and openrouter
// answering. A call under a vercel-first inline policy must fall back,
// both attempts must reach usage_events, and SIGTERM must exit cleanly.
// It uses its own schema, so it can share HELM_TEST_DATABASE_URL with the
// store tests running in parallel.
func TestServeEndToEnd(t *testing.T) {
	base := os.Getenv("HELM_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("HELM_TEST_DATABASE_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dbURL := freshSchema(t, ctx, base, "helm_e2e")
	bin := buildHelm(t)

	runHelm(t, bin, dbURL, nil, "migrate")
	upstreamURL, _ := fakeUpstream(t)
	exec1(t, ctx, dbURL, `update upstreams set enabled = id in ('vercel', 'openrouter'),
		base_url = $1 || '/' || id || '/v1'`, upstreamURL)
	secret, entry := callerSecret(t, bin)

	api := "127.0.0.1:47310"
	helm := startServe(t, bin, dbURL, "HELM_CALLER_SECRETS="+entry, "HELM_API_ADDR="+api,
		"HELM_ADMIN_ADDR=127.0.0.1:47311", "OPENROUTER_API_KEY=k", "AI_GATEWAY_API_KEY=k")

	body, events := streamWithFallback(t, "http://"+api, secret)
	if !strings.Contains(body, `"delta":"Hel"`) || !strings.Contains(events, `"endpoint":"anthropic/claude-sonnet-4-5@openrouter"`) ||
		!strings.Contains(events, `"class":"rate_limit"`) {
		t.Fatalf("stream:\n%s", body)
	}

	time.Sleep(1500 * time.Millisecond) // the usage writer flushes every second
	var attempts, failed int
	row := connect(t, ctx, dbURL).QueryRow(ctx,
		`select count(*), count(*) filter (where upstream = 'vercel' and error_class = 'rate_limit') from usage_events`)
	if err := row.Scan(&attempts, &failed); err != nil || attempts != 2 || failed != 1 {
		t.Fatalf("usage_events: %d rows, %d vercel 429s, %v", attempts, failed, err)
	}

	helm.stop(t)
}

// streamWithFallback sends a native stream under an inline vercel-first
// policy; it returns the whole body and the final `helm` event.
func streamWithFallback(t *testing.T, base, secret string) (body, summary string) {
	pol := `{"name":"e2e","models":["*"],"rules":[{"name":"vercel-first","match":{},"endpoints":["vercel","openrouter"]}]}`
	hash, _ := policy.Hash([]byte(pol))
	req, _ := http.NewRequest("POST", base+"/v1/stream", strings.NewReader(
		`{"v":1,"model":"anthropic/claude-sonnet-4-5","policy":`+pol+`,"prompt":[{"role":"user","content":[{"type":"text","text":"hi"}]}]}`))
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("x-helm-tenant", "oboe:user:1")
	req.Header.Set("x-helm-policy-hash", hash)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var all strings.Builder
	var last string
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() {
		all.WriteString(sc.Text() + "\n")
		if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
			last = data
		}
	}
	return all.String(), last
}
