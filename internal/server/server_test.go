package server

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/notshekhar/helm/internal/caller"
)

type fakeDB struct{ err error }

func (f fakeDB) Ping(context.Context) error { return f.err }

// newTestServer returns a server whose only caller is "oboe", plus oboe's
// secret.
func newTestServer(t *testing.T, db Pinger) (*Server, string) {
	t.Helper()
	callers, secret := oboeOnly(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(Deps{Logger: logger, Callers: callers, DB: db}), secret
}

// oboeOnly is a registry holding one fresh secret, oboe's.
func oboeOnly(t *testing.T) (*caller.Registry, string) {
	t.Helper()
	secret, hashHex, err := caller.NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := caller.ParseHash(hashHex)
	callers, err := caller.NewRegistry([]caller.Secret{{Caller: "oboe", Hash: hash}})
	if err != nil {
		t.Fatal(err)
	}
	return callers, secret
}

func do(h http.Handler, method, path string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func errorClass(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("not an error body: %q", rec.Body.String())
	}
	return body.Error.Class
}

func TestV1NeedsACallerSecret(t *testing.T) {
	s, secret := newTestServer(t, fakeDB{})
	api := s.APIHandler()

	cases := map[string]struct {
		auth   string
		status int
		class  string
	}{
		"no header":      {"", http.StatusUnauthorized, "unauthorized"},
		"wrong scheme":   {"Basic " + secret, http.StatusUnauthorized, "unauthorized"},
		"unknown secret": {"Bearer helm_cs_wrong", http.StatusUnauthorized, "unauthorized"},
		// A known caller gets past auth to the request check: no body is a 400.
		"known caller": {"Bearer " + secret, http.StatusBadRequest, "invalid_request"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rec := do(api, "POST", "/v1/stream", map[string]string{"Authorization": tc.auth})
			if rec.Code != tc.status || errorClass(t, rec) != tc.class {
				t.Fatalf("got %d %q, want %d %q", rec.Code, errorClass(t, rec), tc.status, tc.class)
			}
		})
	}
}

func TestErrorsCarryTheRequestID(t *testing.T) {
	s, _ := newTestServer(t, fakeDB{})
	rec := do(s.APIHandler(), "POST", "/v1/stream", map[string]string{"X-Request-Id": "oboe-abc-123"})

	if got := rec.Header().Get("X-Request-Id"); got != "oboe-abc-123" {
		t.Errorf("a sane caller request id must be kept, got %q", got)
	}
	if !strings.Contains(rec.Body.String(), `"requestId":"oboe-abc-123"`) {
		t.Errorf("error body must carry the request id: %s", rec.Body.String())
	}
}

func TestUnsafeRequestIDIsReplaced(t *testing.T) {
	s, _ := newTestServer(t, fakeDB{})
	for _, bad := range []string{"has space", strings.Repeat("x", 200), "tab\tchar"} {
		rec := do(s.APIHandler(), "GET", "/healthz", map[string]string{"X-Request-Id": bad})
		if got := rec.Header().Get("X-Request-Id"); got == bad || len(got) != 32 {
			t.Errorf("request id %q should be replaced by a generated one, got %q", bad, got)
		}
	}
}

func TestHealthOnBothListeners(t *testing.T) {
	s, _ := newTestServer(t, fakeDB{})
	for name, h := range map[string]http.Handler{"api": s.APIHandler(), "admin": s.AdminHandler()} {
		if rec := do(h, "GET", "/healthz", nil); rec.Code != http.StatusOK {
			t.Errorf("%s /healthz = %d", name, rec.Code)
		}
	}
}

func TestReadyz(t *testing.T) {
	up, _ := newTestServer(t, fakeDB{})
	if rec := do(up.APIHandler(), "GET", "/readyz", nil); rec.Code != http.StatusOK {
		t.Errorf("ready server: %d", rec.Code)
	}

	down, _ := newTestServer(t, fakeDB{err: errors.New("connection refused")})
	if rec := do(down.APIHandler(), "GET", "/readyz", nil); rec.Code != http.StatusServiceUnavailable || errorClass(t, rec) != "not_ready" {
		t.Errorf("database down: %d %s", rec.Code, rec.Body.String())
	}

	draining, _ := newTestServer(t, fakeDB{})
	draining.draining.Store(true)
	if rec := do(draining.APIHandler(), "GET", "/readyz", nil); rec.Code != http.StatusServiceUnavailable || errorClass(t, rec) != "shutdown" {
		t.Errorf("draining: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPanicBecomesA500(t *testing.T) {
	s, _ := newTestServer(t, fakeDB{})
	h := s.common(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	rec := do(h, "GET", "/", nil)
	if rec.Code != http.StatusInternalServerError || errorClass(t, rec) != "internal" {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
}

func TestAccessLogNamesTheCaller(t *testing.T) {
	var logs strings.Builder
	s, secret := newTestServer(t, fakeDB{})
	s.deps.Logger = slog.New(slog.NewTextHandler(&logs, nil))

	do(s.APIHandler(), "POST", "/v1/nothing-here", map[string]string{"Authorization": "Bearer " + secret})

	line := logs.String()
	if !strings.Contains(line, "caller=oboe") || !strings.Contains(line, "status=404") {
		t.Fatalf("access log should name the caller and status: %s", line)
	}
	if strings.Contains(line, secret) {
		t.Fatal("the caller secret must never be logged")
	}
}
