package admin

import (
	"context"
	"encoding/json/v2"
	"strings"
	"testing"
	"time"

	op "github.com/notshekhar/helm/internal/operator"
	"github.com/notshekhar/helm/internal/policy"
)

// fresh signs p in again — a new, freshly stepped-up session — without
// going through the per-address sign-in limit.
func (p *person) fresh() *person {
	login, err := p.e.svc.Login(context.Background(), p.email, password, p.e.code(p.email), op.Meta{})
	if err != nil {
		p.e.t.Fatalf("login %s: %v", p.email, err)
	}
	return &person{e: p.e, email: p.email, cookie: login.SessionSecret, csrf: login.Principal.CSRF}
}

// team signs up one person per role.
func team(e *env) map[op.Role]*person {
	owner := e.owner()
	admin := e.invite(owner, "admin@x.test", op.Admin)
	return map[op.Role]*person{
		op.Owner: owner, op.Admin: admin,
		op.Operator: e.invite(admin, "operator@x.test", op.Operator),
		op.Viewer:   e.invite(admin, "viewer@x.test", op.Viewer),
	}
}

// Every route × every role: refused by the route table exactly when the
// role lacks the route's permission. Generated, so a new route is
// covered the moment it's declared.
func TestPermissionMatrix(t *testing.T) {
	e := newEnv(t)
	people := team(e)
	for _, rt := range routes {
		if rt.perm == "" {
			continue
		}
		path := strings.ReplaceAll(rt.path, "{id}", "nobody")
		for _, role := range op.Roles {
			_, body := people[role].fresh().do(rt.method, path, map[string]any{}, nil)
			denied := errClass(body) == "missing_permission"
			if denied == role.Can(rt.perm) {
				t.Errorf("%s %s as %s: denied=%v, want %v (%s)", rt.method, rt.path, role, denied, !role.Can(rt.perm), body)
			}
		}
	}
}

func TestPublicRoutesAreOnlySignIn(t *testing.T) {
	for _, rt := range routes {
		if rt.perm == "" && !strings.HasPrefix(rt.path, "/admin/setup") && rt.path != "/admin/login" {
			t.Errorf("%s is public", rt.path)
		}
	}
}

// Seed a provider key and a token, then read every GET route as an
// owner: neither secret comes back, anywhere.
func TestNoSecretLeaves(t *testing.T) {
	e := newEnv(t)
	owner := e.owner()
	if status, body := owner.do("PUT", "/admin/upstreams/openrouter/credential", map[string]string{"key": providerKey}, nil); status != 200 {
		t.Fatalf("store key: %d %s", status, body)
	}
	var tok struct {
		Token string `json:"token"`
	}
	owner.do("POST", "/admin/me/tokens", map[string]any{"name": "ci", "role": "viewer", "ttlHours": 1}, &tok)
	if !strings.HasPrefix(tok.Token, op.TokenPrefix) {
		t.Fatalf("token: %+v", tok)
	}
	if got := e.holder.Current().Upstreams["openrouter"].Credential; got != "stored:openrouter" {
		t.Fatalf("the upstream still points at %s, not the key just stored", got)
	}
	if key, _ := e.stored.Resolve("stored:openrouter"); key != providerKey {
		t.Fatal("the stored key didn't reach the adapters")
	}
	for _, rt := range routes {
		if rt.method != "GET" {
			continue
		}
		_, body := owner.do("GET", strings.ReplaceAll(rt.path, "{id}", "x"), nil, nil)
		for _, s := range []string{providerKey, tok.Token, owner.cookie} {
			if strings.Contains(body, s) {
				t.Errorf("GET %s leaked a secret: %s", rt.path, body)
			}
		}
	}
	for _, entry := range e.audit.entries {
		if strings.Contains(strings.Join([]string{entry.Target, toString(entry.Before), toString(entry.After)}, " "), providerKey) {
			t.Errorf("audit entry holds the key: %+v", entry)
		}
	}
}

// toString is v as JSON, for searching and comparing audit diffs.
func toString(v any) string {
	if v == nil {
		return ""
	}
	b, _ := json.Marshal(v, json.Deterministic(true))
	return string(b)
}

// Every mutating route writes exactly one audit entry. A route missing
// from cases fails the test, so adding a route means adding its case.
func TestAuditCoverage(t *testing.T) {
	e := newEnv(t)
	people := team(e)
	owner := people[op.Owner]
	ctx := context.Background()
	newInvite := func(email string) string {
		link, err := e.svc.Invite(ctx, op.Principal{Role: op.Owner}, email, op.Viewer)
		if err != nil {
			t.Fatal(err)
		}
		return link
	}
	link := newInvite("new@x.test")
	var tokenID, otherSession string
	var enrolling *person // one session through 2FA's begin and confirm

	cases := map[string]func() (int, string){
		"POST /admin/setup": func() (int, string) {
			return (&person{e: e}).do("POST", "/admin/setup", map[string]string{"invite": link, "password": password}, nil)
		},
		"POST /admin/login": func() (int, string) {
			return (&person{e: e}).do("POST", "/admin/login", map[string]string{"email": "viewer@x.test", "password": password}, nil)
		},
		"POST /admin/logout": func() (int, string) { return owner.fresh().do("POST", "/admin/logout", nil, nil) },
		"POST /admin/step-up": func() (int, string) {
			return owner.fresh().do("POST", "/admin/step-up", map[string]string{"password": password}, nil)
		},
		"POST /admin/me/2fa": func() (int, string) {
			var begun struct {
				TOTPSecret string `json:"totpSecret"`
			}
			enrolling = people[op.Viewer].fresh()
			status, body := enrolling.do("POST", "/admin/me/2fa", nil, &begun)
			e.totp[enrolling.email] = begun.TOTPSecret
			return status, body
		},
		"POST /admin/me/2fa/confirm": func() (int, string) {
			return enrolling.do("POST", "/admin/me/2fa/confirm", map[string]string{"code": e.code(enrolling.email)}, nil)
		},
		"DELETE /admin/me/2fa": func() (int, string) {
			return people[op.Viewer].fresh().do("DELETE", "/admin/me/2fa", nil, nil)
		},
		"POST /admin/me/password": func() (int, string) {
			return people[op.Viewer].fresh().do("POST", "/admin/me/password", map[string]string{"current": password, "next": password}, nil)
		},
		"DELETE /admin/me/sessions/{id}": func() (int, string) {
			otherSession = sessionIDOf(t, owner.fresh())
			return owner.fresh().do("DELETE", "/admin/me/sessions/"+otherSession, nil, nil)
		},
		"POST /admin/me/tokens": func() (int, string) {
			var tok struct {
				ID string `json:"id"`
			}
			status, body := owner.do("POST", "/admin/me/tokens", map[string]any{"name": "ci", "role": "viewer", "ttlHours": 1}, &tok)
			tokenID = tok.ID
			return status, body
		},
		"DELETE /admin/me/tokens/{id}": func() (int, string) {
			return owner.do("DELETE", "/admin/me/tokens/"+tokenID, nil, nil)
		},
		"POST /admin/operators": func() (int, string) {
			return owner.fresh().do("POST", "/admin/operators", map[string]any{"email": "later@x.test", "role": "viewer"}, nil)
		},
		"PUT /admin/operators/{id}/role": func() (int, string) {
			return owner.fresh().do("PUT", "/admin/operators/"+accountID(t, e, "operator@x.test")+"/role", map[string]string{"role": "viewer"}, nil)
		},
		"POST /admin/operators/{id}/reset-2fa": func() (int, string) {
			return owner.fresh().do("POST", "/admin/operators/"+accountID(t, e, "operator@x.test")+"/reset-2fa", nil, nil)
		},
		"POST /admin/operators/{id}/deactivate": func() (int, string) {
			return owner.fresh().do("POST", "/admin/operators/"+accountID(t, e, "operator@x.test")+"/deactivate", nil, nil)
		},
		"PUT /admin/upstreams/{id}/credential": func() (int, string) {
			return owner.fresh().do("PUT", "/admin/upstreams/openrouter/credential", map[string]string{"key": providerKey}, nil)
		},
		"PUT /admin/upstreams/{id}": func() (int, string) {
			return owner.fresh().do("PUT", "/admin/upstreams/groq", map[string]any{"adapter": "openaicompat",
				"baseURL": "https://groq.test/v1", "credential": "env:GROQ_API_KEY", "enabled": false}, nil)
		},
		"PUT /admin/upstreams/{id}/enabled": func() (int, string) {
			return owner.do("PUT", "/admin/upstreams/groq/enabled", map[string]bool{"enabled": true}, nil)
		},
		"PUT /admin/policies/{name}": func() (int, string) {
			return owner.do("PUT", "/admin/policies/chat", map[string]any{"policy": map[string]any{"name": "chat", "models": []string{"acme/*"}}}, nil)
		},
		"POST /admin/policies/{name}/rollback": func() (int, string) {
			return owner.do("POST", "/admin/policies/default/rollback", map[string]int{"version": 1}, nil)
		},
		"PUT /admin/callers/{id}": func() (int, string) {
			return owner.fresh().do("PUT", "/admin/callers/market", map[string]any{"ceiling": map[string]any{
				"upstreams": []string{"openrouter"}, "models": []string{"*"}, "tenants": []string{"market:*"}}}, nil)
		},
		"POST /admin/callers/{id}/secrets": func() (int, string) {
			return owner.fresh().do("POST", "/admin/callers/market/secrets", nil, nil)
		},
		"POST /admin/health/reset": func() (int, string) {
			return owner.do("POST", "/admin/health/reset", map[string]string{"endpoint": "acme/chat@openrouter"}, nil)
		},
		"POST /admin/catalog/reload": func() (int, string) {
			return owner.do("POST", "/admin/catalog/reload", nil, nil)
		},
		"POST /admin/policies/inline/{hash}/promote": func() (int, string) {
			body := []byte(`{"name":"oboe-chat","models":["acme/*"]}`)
			hash, _ := policy.Hash(body)
			e.config.seeInline(hash, "oboe", body)
			return owner.do("POST", "/admin/policies/inline/"+hash+"/promote", nil, nil)
		},
		"PUT /admin/upstreams/{id}/models/{model...}": func() (int, string) {
			return owner.do("PUT", "/admin/upstreams/openrouter/models/acme/extra", map[string]any{"upstreamModel": "acme-extra", "price": map[string]int{"input": 1, "output": 1}}, nil)
		},
		"DELETE /admin/upstreams/{id}/models/{model...}": func() (int, string) {
			return owner.do("DELETE", "/admin/upstreams/openrouter/models/acme/extra", nil, nil)
		},
		"PUT /admin/catalog/overrides/{key...}": func() (int, string) {
			return owner.do("PUT", "/admin/catalog/overrides/model:acme/mini", map[string]any{"patch": map[string]string{"displayName": "Mini!"}}, nil)
		},
		"DELETE /admin/catalog/overrides/{key...}": func() (int, string) {
			return owner.do("DELETE", "/admin/catalog/overrides/model:acme/mini", nil, nil)
		},
		"DELETE /admin/callers/{id}/secrets/{n}": func() (int, string) {
			return owner.fresh().do("DELETE", "/admin/callers/market/secrets/1", nil, nil)
		},
	}
	var order []string // the table's order: 2FA's begin, confirm, off follow each other
	for _, rt := range routes {
		if rt.mutating() {
			order = append(order, rt.method+" "+rt.path)
		}
	}
	for _, key := range order {
		do, ok := cases[key]
		if !ok {
			t.Errorf("%s has no audit case", key)
			continue
		}
		before := e.audit.count()
		status, body := do()
		after := e.audit.count()
		if status != 200 || after-before != 1 {
			t.Errorf("%s: %d, %d audit entries (want 1): %s", key, status, after-before, body)
		}
	}
	for _, entry := range e.audit.entries {
		if entry.Action == "credential.replace" && toString(entry.After) != toString(map[string]string{"key": "••••1234"}) {
			t.Errorf("credential entry: %+v", entry)
		}
	}
}

func TestFailedLoginIsAudited(t *testing.T) {
	e := newEnv(t)
	e.owner()
	before := e.audit.count()
	status, _ := (&person{e: e}).do("POST", "/admin/login", map[string]string{"email": "owner@x.test", "password": "wrong password!!", "code": "000000"}, nil)
	if status != 401 || e.audit.count() != before+1 || e.audit.entries[before].Action != "login.failed" {
		t.Fatalf("%d %+v", status, e.audit.entries[before:])
	}
}

func TestStepUpForAKey(t *testing.T) {
	e := newEnv(t)
	owner := e.owner()
	e.clk.t = e.clk.t.Add(15 * time.Minute)
	put := func() (int, string) {
		return owner.do("PUT", "/admin/upstreams/openrouter/credential", map[string]string{"key": providerKey}, nil)
	}
	if status, body := put(); status != 403 || errClass(body) != "step_up_required" {
		t.Fatalf("15-minute-old login: %d %s", status, body)
	}
	if status, body := owner.do("POST", "/admin/step-up", map[string]string{"password": password}, nil); status != 200 {
		t.Fatalf("step-up: %d %s", status, body)
	}
	if status, body := put(); status != 200 {
		t.Fatalf("after step-up: %d %s", status, body)
	}
	// A key that fails its test call isn't stored unless asked.
	status, body := owner.do("PUT", "/admin/upstreams/openrouter/credential", map[string]string{"key": "wrong-key-5678"}, nil)
	if status != 400 || !strings.Contains(body, "saveAnyway") {
		t.Errorf("bad key: %d %s", status, body)
	}
}

func TestCSRF(t *testing.T) {
	e := newEnv(t)
	owner := e.owner()
	body := map[string]any{"name": "ci", "role": "viewer", "ttlHours": 1}

	noToken := &person{e: e, cookie: owner.cookie}
	if status, b := noToken.do("POST", "/admin/me/tokens", body, nil); status != 403 || errClass(b) != "csrf" {
		t.Errorf("no CSRF token: %d %s", status, b)
	}
	foreign := &person{e: e, cookie: owner.cookie, csrf: owner.csrf, origin: "https://evil.test"}
	if status, b := foreign.do("POST", "/admin/me/tokens", body, nil); status != 403 || errClass(b) != "csrf" {
		t.Errorf("foreign origin: %d %s", status, b)
	}
	var tok struct {
		Token string `json:"token"`
	}
	owner.do("POST", "/admin/me/tokens", map[string]any{"name": "ci", "role": "owner", "ttlHours": 1}, &tok)
	bearer := &person{e: e, token: tok.Token}
	if status, b := bearer.do("POST", "/admin/me/tokens", body, nil); status != 200 {
		t.Errorf("a token needs no CSRF: %d %s", status, b)
	}
	if status, _ := bearer.do("PUT", "/admin/upstreams/openrouter/credential", map[string]string{"key": providerKey}, nil); status != 403 {
		t.Errorf("a token without the step-up flag stored a key: %d", status)
	}
}

func sessionIDOf(t *testing.T, p *person) string {
	var all []struct {
		ID      string `json:"id"`
		Current bool   `json:"current"`
	}
	p.do("GET", "/admin/me/sessions", nil, &all)
	for _, s := range all {
		if s.Current {
			return s.ID
		}
	}
	t.Fatal("no current session")
	return ""
}

func accountID(t *testing.T, e *env, email string) string {
	all, _ := e.svc.Accounts(context.Background())
	for _, a := range all {
		if a.Email == email {
			return a.ID
		}
	}
	t.Fatalf("no account %s", email)
	return ""
}

// Sign-in takes the password alone until 2FA is on; then it answers
// code_required, and the same form sends the code.
func TestTwoFactorSignIn(t *testing.T) {
	e := newEnv(t)
	owner := e.owner()
	login := func(code string) (int, string) {
		return (&person{e: e}).do("POST", "/admin/login", map[string]string{"email": owner.email, "password": password, "code": code}, nil)
	}
	if status, body := login(""); status != 200 {
		t.Fatalf("no 2FA, password only: %d %s", status, body)
	}
	e.turnOn2FA(owner)
	if status, body := login(""); status != 401 || errClass(body) != "code_required" {
		t.Fatalf("2FA on, no code: %d %s", status, body)
	}
	var me meBody
	if status, body := (&person{e: e}).do("POST", "/admin/login", map[string]string{"email": owner.email, "password": password, "code": e.code(owner.email)}, &me); status != 200 || !me.TwoFactor {
		t.Fatalf("with the code: %d %s", status, body)
	}
}
