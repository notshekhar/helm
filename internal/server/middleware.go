package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/notshekhar/helm/internal/caller"
)

const requestIDHeader = "X-Request-Id"

// maxRequestIDLen keeps a caller-supplied id from bloating every log line.
const maxRequestIDLen = 128

// requestInfo is what the access log reports about a request. The outermost
// middleware creates it; inner ones fill it in as they learn things (which
// caller it was), so the log line written on the way out has all of it.
type requestInfo struct {
	id     string
	caller caller.ID
}

type requestInfoKey struct{}

func infoFrom(ctx context.Context) *requestInfo {
	if info, ok := ctx.Value(requestInfoKey{}).(*requestInfo); ok {
		return info
	}
	return &requestInfo{}
}

// withRequestID reuses the caller's X-Request-Id when it looks sane, so one
// id follows a request from oboe through helm; otherwise it makes one.
func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(requestIDHeader)
		if !validRequestID(id) {
			id = newRequestID()
		}
		w.Header().Set(requestIDHeader, id)
		ctx := context.WithValue(r.Context(), requestInfoKey{}, &requestInfo{id: id})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func validRequestID(id string) bool {
	if id == "" || len(id) > maxRequestIDLen {
		return false
	}
	for _, c := range id {
		if c < '!' || c > '~' { // printable ASCII, no spaces
			return false
		}
	}
	return true
}

func newRequestID() string {
	b := make([]byte, 16)
	rand.Read(b) // never fails: crypto/rand panics rather than return an error
	return hex.EncodeToString(b)
}

// withAccessLog writes one line per request. It never logs bodies: prompts
// are users' data.
// accessLevel keeps health probes, which a load balancer sends every few
// seconds, out of the info log.
func accessLevel(path string) slog.Level {
	if path == "/healthz" || path == "/readyz" {
		return slog.LevelDebug
	}
	return slog.LevelInfo
}

func (s *Server) withAccessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		info := infoFrom(r.Context())
		s.deps.Logger.LogAttrs(r.Context(), accessLevel(r.URL.Path), "request",
			slog.String("request_id", info.id),
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("status", rec.status),
			slog.String("caller", string(info.caller)),
			slog.Duration("took", time.Since(start)),
		)
	})
}

// withRecover turns a panic in a handler into a 500 instead of a dropped
// connection, and logs it with the request id.
func (s *Server) withRecover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v) // net/http's own way to abort a response; let it through
			}
			s.deps.Logger.Error("panic", "request_id", infoFrom(r.Context()).id, "panic", v)
			writeError(w, r, http.StatusInternalServerError, "internal", "internal error")
		}()
		next.ServeHTTP(w, r)
	})
}

// requireCaller lets a request through only with a known caller secret
// (Authorization: Bearer helm_cs_…), and records which caller it is.
func (s *Server) requireCaller(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secret, ok := bearerToken(r)
		if !ok {
			writeError(w, r, http.StatusUnauthorized, "unauthorized", "missing caller secret")
			return
		}
		id, ok := s.deps.Callers.Identify(secret)
		if !ok {
			writeError(w, r, http.StatusUnauthorized, "unauthorized", "unknown caller secret")
			return
		}
		infoFrom(r.Context()).caller = id
		next.ServeHTTP(w, r.WithContext(caller.WithID(r.Context(), id)))
	})
}

func bearerToken(r *http.Request) (string, bool) {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" {
		return "", false
	}
	return token, true
}
