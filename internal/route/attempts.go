package route

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"

	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/ai/providerutil"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/limit"
	"github.com/notshekhar/helm/internal/upstream"
)

// tryFunc makes one upstream call; success means the answer (or, for a
// stream, its first content) has arrived.
type tryFunc[T any] func(ctx context.Context, m provider.LanguageModel, opts provider.CallOptions) (T, error)

// errSkipped: the endpoint's half-open probe was taken by another request.
// Not an attempt; the next candidate is tried.
var errSkipped = errors.New("endpoint skipped")

// sameEndpointBackoff is the wait before retrying the last candidate left
// after a server or connect error: 250ms to 1s, jittered. A var so tests
// don't sleep.
var sameEndpointBackoff = func() time.Duration {
	return 250*time.Millisecond + rand.N(750*time.Millisecond)
}

// runAttempts tries the candidates in order until one succeeds, a failure
// the policy doesn't retry, or the attempt budget runs out.
func runAttempts[T any](ctx context.Context, r *Router, p *prepared, try tryFunc[T]) (Served, T, error) {
	var zero T
	var failed, saturated []Attempt
	for i := 0; len(failed) < p.settings.MaxAttempts; i++ {
		if i >= len(p.candidates) {
			if !retryLast(ctx, failed) {
				break
			}
			i = len(p.candidates) - 1
		}
		ep := p.candidates[i]
		start := r.Now()
		served, res, err := attempt(ctx, r, p, ep, try)
		if errors.Is(err, errSkipped) {
			continue
		}
		if err == nil {
			r.emitFailed(p, failed, false)
			served.Attempts = failed
			return served, res, nil
		}
		e := Classify(err)
		tried := Attempt{Endpoint: ep.ID(), Class: e.Class, Message: e.Message, Took: r.Now().Sub(start), ep: ep, at: start}
		if e.Class == ClassSaturated { // not an attempt: nothing was sent
			saturated = append(saturated, tried)
			continue
		}
		failed = append(failed, tried)
		if ctx.Err() != nil || !p.settings.RetriesOn(string(e.Class)) {
			r.emitFailed(p, failed, true)
			return Served{}, zero, &Error{Class: e.Class, Message: e.Message, Attempts: failed}
		}
	}
	r.emitFailed(p, failed, true)
	return Served{}, zero, exhausted(failed, saturated)
}

// retryLast says whether to try the last candidate again: only for errors
// a moment's wait can fix, after that moment.
func retryLast(ctx context.Context, failed []Attempt) bool {
	if len(failed) == 0 {
		return false
	}
	if last := failed[len(failed)-1].Class; last != ClassServer && last != ClassConnect {
		return false
	}
	select {
	case <-time.After(sameEndpointBackoff()):
		return true
	case <-ctx.Done():
		return false
	}
}

// exhausted is the error once every allowed attempt failed: timeout when
// they all timed out, else no_endpoint.
func exhausted(failed, saturated []Attempt) *Error {
	if len(failed) == 0 && len(saturated) > 0 {
		return &Error{Class: ClassNoEndpoint, Message: "every endpoint is at its upstream's limit", Attempts: saturated}
	}
	if len(failed) == 0 {
		return fail(ClassNoEndpoint, "every endpoint is down")
	}
	class := ClassTimeout
	for _, a := range failed {
		if a.Class != ClassTimeout {
			class = ClassNoEndpoint
		}
	}
	last := failed[len(failed)-1]
	return &Error{Class: class, Message: last.Message, Attempts: failed}
}

// attempt makes one call to ep and records how it went.
func attempt[T any](ctx context.Context, r *Router, p *prepared, ep catalog.Endpoint, try tryFunc[T]) (Served, T, error) {
	var zero T
	id := ep.ID()
	if !r.health.Claim(id) {
		return Served{}, zero, errSkipped
	}
	up := p.snap.Upstreams[ep.Upstream]
	release, err := r.limits.Acquire(ctx, up, p.tokens)
	if err != nil {
		r.health.Release(id)
		if errors.Is(err, limit.ErrSaturated) {
			err = fail(ClassSaturated, "%s is at its limit", up.ID)
		}
		return Served{}, zero, err
	}
	start := r.Now()
	res, err := call(ctx, r, p, ep, up, try)
	r.record(id, err)
	if err != nil {
		release(0)
		return Served{}, zero, err
	}
	served := Served{Model: ep.Model, Endpoint: ep, free: up.Free, release: release, at: start}
	if p.streaming {
		served.ttft = r.Now().Sub(start)
		r.health.ObserveTTFT(id, served.ttft)
	}
	if p.stickyKey != "" {
		r.sticky.Put(p.stickyKey, id)
	}
	return served, res, nil
}

// call builds ep's model and makes the call itself.
func call[T any](ctx context.Context, r *Router, p *prepared, ep catalog.Endpoint, up upstream.Upstream, try tryFunc[T]) (T, error) {
	var zero T
	model, err := r.Models.LanguageModel(up, ep.UpstreamModel)
	if err != nil {
		return zero, fail(ClassServer, "%v", err)
	}
	opts, err := r.resolveFiles(ctx, model, p.call.Options)
	if err != nil {
		return zero, err
	}
	return try(ctx, model, opts)
}

// record tells health how an attempt went (routing.md#error-classes).
func (r *Router) record(id string, err error) {
	if err == nil {
		r.health.Succeeded(id)
		return
	}
	switch Classify(err).Class {
	case ClassRateLimit:
		after, _ := providerutil.RetryAfter(err)
		r.health.RateLimited(id, after)
	case ClassOverloaded:
		r.health.Overloaded(id)
	case ClassServer, ClassTimeout, ClassConnect:
		r.health.Failed(id)
	case ClassAuth:
		r.health.Broken(id)
	default: // the request's fault, or the caller left: says nothing about the endpoint
		r.health.Release(id)
	}
}
