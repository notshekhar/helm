package main

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// TestAdminEndToEnd runs the operator path on the real binary: the CLI
// makes the first owner, they set up and sign in over HTTP, store a
// provider key, the KEK is rotated, and helm — restarted on the new KEK
// alone, with no env key — serves with the stored key.
func TestAdminEndToEnd(t *testing.T) {
	base := os.Getenv("HELM_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("HELM_TEST_DATABASE_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	dbURL := freshSchema(t, ctx, base, "helm_e2e_admin")
	bin := buildHelm(t)
	oldKEK, newKEK := "HELM_KEK="+strings.Repeat("11", 32), "HELM_KEK="+strings.Repeat("22", 32)

	runHelm(t, bin, dbURL, nil, "migrate")
	upstreamURL, keys := fakeUpstream(t)
	exec1(t, ctx, dbURL, `update upstreams set enabled = (id = 'openrouter'), base_url = $1 || '/' || id || '/v1'`, upstreamURL)
	setupToken := lastField(runHelm(t, bin, dbURL, nil, "admin", "create-owner", "owner@x.test"), "shown once")
	callerKey, entry := callerSecret(t, bin)

	adminAddr := "http://127.0.0.1:47321"
	helm := startServe(t, bin, dbURL, oldKEK, "HELM_CALLER_SECRETS="+entry, "HELM_API_ADDR=127.0.0.1:47320",
		"HELM_ADMIN_ADDR=127.0.0.1:47321", "OPENROUTER_API_KEY=env-key-for-boot")

	browser := signUp(t, adminAddr, setupToken)
	readEveryPage(t, browser)
	status, body := browser.send("PUT", "/admin/upstreams/openrouter/credential",
		`{"key":"sk-stored-key-9999","saveAnyway":true}`)
	if status != 200 {
		t.Fatalf("store key: %d %s", status, body)
	}
	helm.stop(t)

	var sealed string
	connect(t, ctx, dbURL).QueryRow(ctx, `select sealed from credentials where upstream_id = 'openrouter'`).Scan(&sealed)
	if sealed == "" || strings.Contains(sealed, "sk-stored") {
		t.Fatalf("sealed value: %q", sealed)
	}

	// Rotate to the new KEK, then run on it alone, with the stored key in use.
	runHelm(t, bin, dbURL, []string{oldKEK, "HELM_KEK_NEXT=" + strings.Repeat("22", 32)}, "admin", "rotate-kek")
	exec1(t, ctx, dbURL, `update upstreams set credential = 'stored:openrouter' where id = 'openrouter'`)
	helm = startServe(t, bin, dbURL, newKEK, "HELM_CALLER_SECRETS="+entry, "HELM_API_ADDR=127.0.0.1:47320",
		"HELM_ADMIN_ADDR=127.0.0.1:47321") // no OPENROUTER_API_KEY: the stored key must do
	callModel(t, "http://127.0.0.1:47320", callerKey)
	if got, _ := keys.Load("openrouter"); got != "sk-stored-key-9999" {
		t.Fatalf("upstream got key %q, want the stored one", got)
	}
	helm.stop(t)

	var actions []string
	rows, _ := connect(t, ctx, dbURL).Query(ctx, `select action from audit_log order by id`)
	for rows.Next() {
		var a string
		rows.Scan(&a)
		actions = append(actions, a)
	}
	want := "operator.owner.create setup credential.replace kek.rotate"
	if strings.Join(actions, " ") != want {
		t.Errorf("audit: %v, want %s", actions, want)
	}
}

// readEveryPage GETs each read route the dashboard uses, so the real
// binary's wiring and every read query run against Postgres.
func readEveryPage(t *testing.T, b *browser) {
	t.Helper()
	for _, path := range []string{"/admin/me", "/admin/snapshot", "/admin/upstreams", "/admin/credentials",
		"/admin/policies", "/admin/policies/default", "/admin/policies/default/versions", "/admin/callers",
		"/admin/health", "/admin/catalog", "/admin/usage", "/admin/usage/summary", "/admin/usage/live",
		"/admin/audit", "/admin/operators", "/admin/me/sessions", "/admin/me/tokens"} {
		if status, body := b.send("GET", path, ""); status != 200 {
			t.Errorf("GET %s: %d %s", path, status, body)
		}
	}
	dry := `{"request":{"caller":"oboe","tenant":"oboe:1","model":"anthropic/claude-sonnet-4-5"}}`
	if status, body := b.send("POST", "/admin/policies/default/dry-run", dry); status != 200 || !strings.Contains(body, "openrouter") {
		t.Errorf("dry run: %d %s", status, body)
	}
}

// browser is a signed-in session against the admin listener.
type browser struct {
	t            *testing.T
	base, cookie string
	csrf         string
}

func (b *browser) send(method, path, body string) (int, string) {
	req, _ := http.NewRequest(method, b.base+path, strings.NewReader(body))
	if b.cookie != "" {
		req.AddCookie(&http.Cookie{Name: "helm_session", Value: b.cookie})
		req.Header.Set("X-Helm-CSRF", b.csrf)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	for _, c := range res.Cookies() {
		if c.Name == "helm_session" {
			b.cookie = c.Value
		}
	}
	return res.StatusCode, string(raw)
}

// signUp takes an invite through setup, signed in after.
func signUp(t *testing.T, base, token string) *browser {
	b := &browser{t: t, base: base}
	status, body := b.send("POST", "/admin/setup", `{"invite":"`+token+`","password":"correct horse battery"}`)
	var me struct {
		CSRF string `json:"csrf"`
	}
	if json.Unmarshal([]byte(body), &me); status != 200 || me.CSRF == "" || b.cookie == "" {
		t.Fatalf("setup: %d %s", status, body)
	}
	b.csrf = me.CSRF
	return b
}

// callModel streams one native call as oboe through openrouter, and
// wants it answered.
func callModel(t *testing.T, api, secret string) {
	t.Helper()
	if status, body := streamModel(t, api, secret); status != 200 || !strings.Contains(body, `"delta":"Hel"`) {
		t.Fatalf("stream: %d %s", status, body)
	}
}

// streamModel is one native call for anthropic/claude-sonnet-4-5 under
// the default policy.
func streamModel(t *testing.T, api, secret string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", api+"/v1/stream", strings.NewReader(
		`{"v":1,"model":"anthropic/claude-sonnet-4-5","prompt":[{"role":"user","content":[{"type":"text","text":"hi"}]}]}`))
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("x-helm-tenant", "oboe:user:1")
	req.Header.Set("x-helm-policy", "default")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

// lastField is the last word of the line after the one containing marker.
func lastField(out, marker string) string {
	lines := strings.Split(out, "\n")
	for i, l := range lines {
		if strings.Contains(l, marker) && i+1 < len(lines) {
			f := strings.Fields(lines[i+1])
			return f[len(f)-1]
		}
	}
	return ""
}
