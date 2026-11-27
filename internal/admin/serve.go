package admin

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/notshekhar/helm/internal/audit"
	op "github.com/notshekhar/helm/internal/operator"
)

// sessionCookie carries the session secret; the browser never shows it
// to scripts (HttpOnly) or sends it cross-site (SameSite=Strict).
const sessionCookie = "helm_session"

// csrfHeader must echo the session's CSRF token on every mutating
// request made with the cookie.
const csrfHeader = "X-Helm-CSRF"

// call is one admin request on its way through a handler.
type call struct {
	w    http.ResponseWriter
	r    *http.Request
	ctx  context.Context
	deps Deps
	p    op.Principal // zero on public routes
	meta op.Meta

	// What the handler tells the audit log.
	action        string // overrides the route's (login → login.failed)
	target        string
	before, after any

	// afterCommit runs once the change is committed — in-memory state
	// (decrypted keys) must never get ahead of the database.
	afterCommit []func()
}

// serve runs one route: authenticate, authorise, then the handler — with
// the change and its audit entry in one transaction.
func serve(d Deps, rt route, limiter *loginLimiter) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := &call{w: w, r: r, ctx: r.Context(), deps: d, action: rt.action,
			meta: op.Meta{IP: clientIP(r), UserAgent: r.UserAgent()}}
		if rt.perm == "" && !limiter.allow(c.meta.IP) {
			writeError(w, http.StatusTooManyRequests, "rate_limited", "too many sign-in attempts from this address")
			return
		}
		if rt.perm != "" {
			if status, class, msg := authorise(c, rt); status != 0 {
				writeError(w, status, class, msg)
				return
			}
		}
		result, err := run(c, rt)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
}

// authorise finds the principal and checks the route's permission, CSRF
// and step-up. A non-zero status means the request stops there.
func authorise(c *call, rt route) (status int, class, message string) {
	p, viaCookie, err := authenticate(c)
	if err != nil {
		return http.StatusUnauthorized, "unauthorized", "sign in, or send a personal access token"
	}
	c.p = p
	switch {
	case !p.Can(rt.perm):
		return http.StatusForbidden, "missing_permission", "this needs " + string(rt.perm) + ", which your role doesn't have"
	case rt.mutating() && viaCookie && !sameOrigin(c.r):
		return http.StatusForbidden, "csrf", "cross-site request refused"
	case rt.mutating() && viaCookie && subtle.ConstantTimeCompare([]byte(c.r.Header.Get(csrfHeader)), []byte(p.CSRF)) != 1:
		return http.StatusForbidden, "csrf", "missing or wrong " + csrfHeader + " header"
	case rt.stepUp && !p.SteppedUp:
		return http.StatusForbidden, "step_up_required", op.ErrStepUpRequired.Error()
	}
	return 0, "", ""
}

// authenticate reads a bearer token or the session cookie. viaCookie
// says which, since only cookies need CSRF protection.
func authenticate(c *call) (p op.Principal, viaCookie bool, err error) {
	if bearer, ok := strings.CutPrefix(c.r.Header.Get("Authorization"), "Bearer "); ok {
		p, err = c.deps.Operators.Token(c.ctx, strings.TrimSpace(bearer))
		return p, false, err
	}
	cookie, err := c.r.Cookie(sessionCookie)
	if err != nil {
		return op.Principal{}, false, op.ErrUnauthorized
	}
	p, err = c.deps.Operators.Session(c.ctx, cookie.Value)
	return p, true, err
}

// sameOrigin accepts a request with no Origin (not a browser; it still
// needs the CSRF token) or one from helm's own host.
func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	return err == nil && u.Host == r.Host
}

// run calls the handler. A mutating route's change and its audit entry
// commit together; a self-audited route keeps its effects and records
// its outcome either way.
func run(c *call, rt route) (result any, err error) {
	if !rt.mutating() {
		return rt.handle(c)
	}
	if rt.selfAudited {
		result, err = rt.handle(c)
		c.recordOutcome(err)
		return result, err
	}
	err = c.deps.Atomic(c.ctx, func(ctx context.Context) error {
		inner := *c
		inner.ctx = ctx
		if result, err = rt.handle(&inner); err != nil {
			return err
		}
		if rt.reloads {
			if err := c.deps.Reloader.Check(ctx); err != nil {
				return fmt.Errorf("%w: %w", errConfigRefused, err)
			}
			inner.afterCommit = append(inner.afterCommit, func() {
				c.deps.Reloader.Reload(context.WithoutCancel(c.ctx)) // logged inside; NOTIFY retries on every instance
			})
		}
		*c = inner
		return c.deps.Audit.AppendAudit(ctx, c.entry())
	})
	if err == nil {
		for _, fn := range c.afterCommit {
			fn()
		}
	}
	return result, err
}

// recordOutcome writes a self-audited route's entry: its action, or
// action.failed with the reason.
func (c *call) recordOutcome(err error) {
	if err != nil {
		c.action += ".failed"
		c.after = map[string]string{"error": err.Error()}
	}
	c.deps.Audit.AppendAudit(c.ctx, c.entry()) // a lost entry must not undo a sign-in already made
}

func (c *call) entry() audit.Entry {
	return audit.Entry{OperatorID: c.p.AccountID, TokenID: c.p.TokenID, IP: c.meta.IP, UserAgent: c.meta.UserAgent,
		Action: c.action, Target: c.target, Before: c.before, After: c.after,
		RequestID: c.w.Header().Get("X-Request-Id")}
}

// clientIP is the connection's address. helm sits on a private network
// without a proxy in front, so forwarded-for headers aren't trusted.
func clientIP(r *http.Request) string {
	host := r.RemoteAddr
	if i := strings.LastIndex(host, ":"); i > 0 {
		host = host[:i]
	}
	return strings.Trim(host, "[]")
}
