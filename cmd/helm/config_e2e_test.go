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

// TestPolicyEditReachesEveryInstance is H9b's promise on the real binary:
// two helm instances share one database; an operator, invited by the
// owner, edits a policy through instance A with a token, and instance B
// routes by it on its next request — no restart. The same operator is
// refused a provider key, and an invalid edit leaves the old policy
// serving.
func TestPolicyEditReachesEveryInstance(t *testing.T) {
	base := os.Getenv("HELM_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("HELM_TEST_DATABASE_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	dbURL := freshSchema(t, ctx, base, "helm_e2e_config")
	bin := buildHelm(t)
	runHelm(t, bin, dbURL, nil, "migrate")
	upstreamURL, _ := fakeUpstream(t)
	exec1(t, ctx, dbURL, `update upstreams set enabled = (id = 'openrouter'), base_url = $1 || '/' || id || '/v1'`, upstreamURL)
	setupToken := lastField(runHelm(t, bin, dbURL, nil, "admin", "create-owner", "owner@x.test"), "shown once")
	callerKey, entry := callerSecret(t, bin)
	common := []string{"HELM_CALLER_SECRETS=" + entry, "OPENROUTER_API_KEY=k"}

	a := startServe(t, bin, dbURL, append(common, "HELM_API_ADDR=127.0.0.1:47330", "HELM_ADMIN_ADDR=127.0.0.1:47331")...)
	b := startServe(t, bin, dbURL, append(common, "HELM_API_ADDR=127.0.0.1:47340", "HELM_ADMIN_ADDR=127.0.0.1:47341")...)
	apiB := "http://127.0.0.1:47340"
	callModel(t, apiB, callerKey) // default allows every model

	operator := inviteOperator(t, signUp(t, "http://127.0.0.1:47331", setupToken))
	if status, body := operator.send("PUT", "/admin/upstreams/openrouter/credential", `{"key":"sk-operator-1234","saveAnyway":true}`); status != 403 {
		t.Errorf("an operator stored a provider key: %d %s", status, body)
	}
	token := operator.token(t)

	edit := `{"policy":{"name":"default","models":["openai/*"]},"note":"openai only"}`
	if status, body := bearer(t, "http://127.0.0.1:47331", token, "PUT", "/admin/policies/default", edit); status != 200 {
		t.Fatalf("edit with a token: %d %s", status, body)
	}
	waitFor(t, ctx, "instance B to drop anthropic", func() bool {
		status, _ := streamModel(t, apiB, callerKey)
		return status != 200
	})

	bad := `{"policy":{"name":"default","models":["nobody/*"]}}`
	if status, body := bearer(t, "http://127.0.0.1:47331", token, "PUT", "/admin/policies/default", bad); status != 400 || !strings.Contains(body, "config_refused") {
		t.Fatalf("an invalid edit: %d %s", status, body)
	}
	var heads []struct {
		Version int64 `json:"version"`
	}
	_, list := bearer(t, "http://127.0.0.1:47341", token, "GET", "/admin/policies", "")
	if json.Unmarshal([]byte(list), &heads); len(heads) != 1 || heads[0].Version != 2 {
		t.Fatalf("instance B's policies after the refused edit: %s", list)
	}
	a.stop(t)
	b.stop(t)
}

// inviteOperator has the owner invite operator@x.test and signs them up.
func inviteOperator(t *testing.T, owner *browser) *browser {
	t.Helper()
	status, body := owner.send("POST", "/admin/operators", `{"email":"operator@x.test","role":"operator"}`)
	var out struct {
		Invite string `json:"invite"`
	}
	if json.Unmarshal([]byte(body), &out); status != 200 || out.Invite == "" {
		t.Fatalf("invite: %d %s", status, body)
	}
	return signUp(t, owner.base, out.Invite)
}

// token makes a personal access token with the browser's own role.
func (b *browser) token(t *testing.T) string {
	t.Helper()
	status, body := b.send("POST", "/admin/me/tokens", `{"name":"ci","role":"operator","ttlHours":1}`)
	var out struct {
		Token string `json:"token"`
	}
	if json.Unmarshal([]byte(body), &out); status != 200 || out.Token == "" {
		t.Fatalf("token: %d %s", status, body)
	}
	return out.Token
}

// bearer is one admin request with a token: no cookie, no CSRF header.
func bearer(t *testing.T, base, token, method, path, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, base+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

// waitFor polls until ok, for a change that arrives asynchronously.
func waitFor(t *testing.T, ctx context.Context, what string, ok func() bool) {
	t.Helper()
	for !ok() {
		select {
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s", what)
		case <-time.After(20 * time.Millisecond):
		}
	}
}
