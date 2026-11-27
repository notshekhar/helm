package admin

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/notshekhar/helm/internal/adapter"
	"github.com/notshekhar/helm/internal/audit"
	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	op "github.com/notshekhar/helm/internal/operator"
	"github.com/notshekhar/helm/internal/policy"
	"github.com/notshekhar/helm/internal/reload"
	router "github.com/notshekhar/helm/internal/route"
	"github.com/notshekhar/helm/internal/secret"
	"github.com/notshekhar/helm/internal/snapshot"
	"github.com/notshekhar/helm/internal/storage"
	"github.com/notshekhar/helm/internal/upstream"
)

const password = "correct horse battery"

// providerKey is the key the tests store; it must never come back out.
const providerKey = "sk-or-v1-VERY-SECRET-KEY-1234"

type fakeAudit struct {
	mu      sync.Mutex
	entries []audit.Entry
}

func (f *fakeAudit) AppendAudit(_ context.Context, e audit.Entry) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.entries = append(f.entries, e)
	return nil
}

func (f *fakeAudit) ListAudit(context.Context, audit.Filter) ([]audit.Entry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]audit.Entry{}, f.entries...), nil
}

func (f *fakeAudit) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.entries)
}

type fakeCredentials struct {
	mu   sync.Mutex
	rows map[string]storage.Credential
}

func (f *fakeCredentials) PutCredential(_ context.Context, id, _, last4, by string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows[id] = storage.Credential{UpstreamID: id, Last4: last4, SetBy: by, SetAt: time.Unix(0, 0)}
	return nil
}

func (f *fakeCredentials) ListCredentials(context.Context) ([]storage.Credential, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []storage.Credential
	for _, c := range f.rows {
		out = append(out, c)
	}
	return out, nil
}

// fakeUsage has one day and one attempt on record.
type fakeUsage struct{}

func (fakeUsage) UsageDays(_ context.Context, from, to time.Time) ([]storage.UsageDay, error) {
	return []storage.UsageDay{{Day: to, TenantPrefix: "oboe", Model: "acme/chat", Upstream: "openrouter", Requests: 3, CostMicroUSD: 1200}}, nil
}

func (fakeUsage) RecentUsage(_ context.Context, f storage.UsageFilter) ([]storage.UsageEvent, error) {
	return []storage.UsageEvent{{RequestID: "req-1", Tenant: "oboe:user:1", Model: "acme/chat", Status: "ok"}}, nil
}

func (fakeUsage) UsageLive(context.Context, time.Time, time.Time) ([]storage.UpstreamLive, error) {
	return []storage.UpstreamLive{{Upstream: "openrouter", Attempts: 10, PerMinute: 2, P95ms: 750}}, nil
}

func (fakeUsage) SpendSince(context.Context, time.Time) ([]storage.UpstreamSpend, error) {
	return []storage.UpstreamSpend{{Upstream: "openrouter", Requests: 3, CostMicroUSD: 1200}}, nil
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

// env is an admin API over fakes, with its clock in the test's hands.
// The snapshot and reloader are real, over the fake config tables.
type env struct {
	t      *testing.T
	srv    *httptest.Server
	clk    *clock
	audit  *fakeAudit
	stored *adapter.StoredKeys
	svc    *op.Service
	totp   map[string]string
	config *fakeConfig
	holder *snapshot.Holder
}

// testCatalog lists acme/chat and acme/mini on openrouter.
var testCatalog = catalog.Raw{"openrouter": {Models: map[string]catalog.RawModel{
	"acme/chat": {Name: "Chat", Canonical: "acme/chat", Cost: &catalog.RawCost{Input: 1, Output: 2}},
	"acme/mini": {Name: "Mini", Canonical: "acme/mini", Cost: &catalog.RawCost{Input: 1, Output: 1}},
}}}

// newConfig is the config every env starts with: openrouter, the
// seeded policies and an oboe ceiling.
func newConfig(t *testing.T, now func() time.Time) (*fakeConfig, *snapshot.Holder, *reload.Reloader) {
	bodies, err := policy.SeedBodies()
	if err != nil {
		t.Fatal(err)
	}
	cfg := newFakeConfig(
		[]upstream.Upstream{{ID: "openrouter", Adapter: "openaicompat", BaseURL: "https://openrouter.test/v1",
			Credential: "env:OPENROUTER_API_KEY", CatalogKey: "openrouter", Enabled: true}},
		bodies,
		map[caller.ID]caller.Ceiling{"oboe": {Upstreams: []string{"*"}, Models: []string{"*"}, Tenants: []string{"oboe:*"}}})
	loaded, err := reload.Load(context.Background(), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	holder, err := snapshot.New(testCatalog, loaded, snapshot.Options{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	return cfg, holder, &reload.Reloader{Holder: holder, Source: cfg, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func newEnv(t *testing.T) *env {
	clk := &clock{t: time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)}
	ring, _ := secret.NewKeyring(make([]byte, secret.KeySize), nil)
	config, holder, reloader := newConfig(t, clk.now)
	e := &env{t: t, clk: clk, audit: &fakeAudit{}, stored: adapter.NewStoredKeys(),
		svc: op.New(op.NewMemStore(), clk.now), totp: map[string]string{}, config: config, holder: holder}
	h, err := Handler(Deps{
		Operators: e.svc, Audit: e.audit,
		Atomic:      config.atomic,
		Credentials: &fakeCredentials{rows: map[string]storage.Credential{}},
		Keyring:     ring, StoredKeys: e.stored,
		TestKey: func(_ context.Context, _, key string) error {
			if !strings.HasPrefix(key, "sk-") {
				return errors.New("401 from upstream")
			}
			return nil
		},
		Upstreams: config, Policies: config, Callers: config, Overrides: config, Inline: config,
		TestUpstream: func(_ context.Context, id string) error {
			if id != "openrouter" {
				return errors.New("401 from upstream")
			}
			return nil
		},
		Snapshots: holder, Reloader: reloader,
		Router: router.New(router.Deps{Snapshots: holder, Now: clk.now}),
		Usage:  fakeUsage{},
		ReloadCatalog: func(context.Context) error {
			_, err := holder.ReplaceCatalog(testCatalog)
			return err
		},
		Now: clk.now,
	})
	if err != nil {
		t.Fatal(err)
	}
	e.srv = httptest.NewServer(h)
	t.Cleanup(e.srv.Close)
	return e
}

// code is the next TOTP code for email (the clock moves a step, since a
// step once used is refused).
func (e *env) code(email string) string {
	e.clk.t = e.clk.t.Add(30 * time.Second)
	c, _ := op.TOTPCode(e.totp[email], e.clk.t.Unix()/30)
	return c
}

// person is a signed-in browser: cookie and CSRF token.
type person struct {
	e      *env
	email  string
	cookie string
	csrf   string
	token  string // set to call with a bearer token instead
	origin string
}

func (e *env) signUp(link, email string) *person {
	e.t.Helper()
	p := &person{e: e, email: email}
	if status, body := p.do("POST", "/admin/setup", map[string]string{"invite": link, "password": password}, nil); status != 200 {
		e.t.Fatalf("setup %s: %d %s", email, status, body)
	}
	return p
}

// turnOn2FA scans and confirms an authenticator for p, as the Account
// page does.
func (e *env) turnOn2FA(p *person) {
	e.t.Helper()
	var begun struct {
		TOTPSecret string `json:"totpSecret"`
	}
	if status, body := p.do("POST", "/admin/me/2fa", nil, &begun); status != 200 {
		e.t.Fatalf("begin 2FA %s: %d %s", p.email, status, body)
	}
	e.totp[p.email] = begun.TOTPSecret
	if status, body := p.do("POST", "/admin/me/2fa/confirm", map[string]string{"code": e.code(p.email)}, nil); status != 200 {
		e.t.Fatalf("confirm 2FA %s: %d %s", p.email, status, body)
	}
}

func (e *env) owner() *person {
	link, err := e.svc.BootstrapOwner(context.Background(), "owner@x.test", false)
	if err != nil {
		e.t.Fatal(err)
	}
	return e.signUp(link, "owner@x.test")
}

// invite has by invite email as role and signs them up.
func (e *env) invite(by *person, email string, role op.Role) *person {
	var out struct {
		Invite string `json:"invite"`
	}
	if status, body := by.do("POST", "/admin/operators", map[string]any{"email": email, "role": role}, &out); status != 200 {
		e.t.Fatalf("invite %s: %d %s", email, status, body)
	}
	return e.signUp(out.Invite, email)
}

// do sends one request as p and returns the status and raw body,
// decoding into out when given. It remembers a session cookie and CSRF
// token from any answer that sets them.
func (p *person) do(method, path string, body any, out any) (int, string) {
	var reader io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = strings.NewReader(string(b))
	}
	req, _ := http.NewRequest(method, p.e.srv.URL+path, reader)
	switch {
	case p.token != "":
		req.Header.Set("Authorization", "Bearer "+p.token)
	case p.cookie != "":
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: p.cookie})
		req.Header.Set(csrfHeader, p.csrf)
	}
	if p.origin != "" {
		req.Header.Set("Origin", p.origin)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		p.e.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	for _, c := range res.Cookies() {
		if c.Name == sessionCookie {
			p.cookie = c.Value
		}
	}
	var me struct {
		CSRF string `json:"csrf"`
	}
	if json.Unmarshal(raw, &me) == nil && me.CSRF != "" {
		p.csrf = me.CSRF
	}
	if out != nil {
		json.Unmarshal(raw, out)
	}
	return res.StatusCode, string(raw)
}

// errClass reads an error answer's class.
func errClass(body string) string {
	var e struct {
		Error struct {
			Class string `json:"class"`
		} `json:"error"`
	}
	json.Unmarshal([]byte(body), &e)
	return e.Error.Class
}
