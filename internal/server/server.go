// Package server is helm's HTTP layer: the API listener our backends call
// and the admin listener for operators. Routing logic lives elsewhere; this
// package only accepts, authenticates and answers requests.
package server

import (
	"context"
	"log/slog"
	"net/http"
	"sync/atomic"

	"github.com/notshekhar/helm/internal/caller"
)

// Pinger is the one thing the server needs from the database: whether it
// answers. A fake in tests.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Callers finds the caller a secret belongs to; *snapshot.Holder in
// production, so a secret added on the dashboard works on the next request.
type Callers interface {
	Identify(secret string) (caller.ID, bool)
}

// Deps is what the server is built from.
type Deps struct {
	Logger    *slog.Logger
	Callers   Callers
	DB        Pinger
	Router    Router
	Admin     http.Handler // /admin/* on the admin listener; nil = not mounted
	Dashboard http.Handler // /dashboard/ on the admin listener; nil = not mounted
}

// Server holds the handlers for both listeners.
type Server struct {
	deps     Deps
	draining atomic.Bool // set on shutdown so /readyz turns away new traffic
	cutoff   *cutoff
}

// New builds a server. It starts nothing; see Run.
func New(deps Deps) *Server {
	return &Server{deps: deps, cutoff: newCutoff()}
}

// APIHandler serves the API listener: /v1/* for callers, plus health.
func (s *Server) APIHandler() http.Handler {
	mux := http.NewServeMux()
	s.mountHealth(mux)
	mux.Handle("POST /v1/stream", s.requireCaller(http.HandlerFunc(s.stream)))
	mux.Handle("POST /v1/generate", s.requireCaller(http.HandlerFunc(s.generate)))
	mux.Handle("POST /v1/chat/completions", s.requireCaller(http.HandlerFunc(s.chatCompletions)))
	mux.Handle("GET /v1/models", s.requireCaller(http.HandlerFunc(s.models)))
	mux.Handle("POST /v1/models", s.requireCaller(http.HandlerFunc(s.models)))
	mux.Handle("/v1/", s.requireCaller(http.HandlerFunc(notFound)))
	return s.common(mux)
}

// AdminHandler serves the admin listener: health, the operators' admin
// API, and the dashboard that uses it.
func (s *Server) AdminHandler() http.Handler {
	mux := http.NewServeMux()
	s.mountHealth(mux)
	if s.deps.Admin != nil {
		mux.Handle("/admin/", s.deps.Admin)
	}
	if s.deps.Dashboard != nil {
		mux.Handle("/dashboard", s.deps.Dashboard)
		mux.Handle("/dashboard/", s.deps.Dashboard)
	}
	return s.common(mux)
}

// common wraps every request on both listeners: a request id first, so the
// access log and any error carry it, and panic recovery inside the log, so
// a recovered panic is still logged as a 500.
func (s *Server) common(h http.Handler) http.Handler {
	return withRequestID(s.withAccessLog(s.withRecover(h)))
}
