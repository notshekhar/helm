// Package route serves one call: it picks the policy, plans the endpoints,
// and tries them in order until one answers (docs/helm/routing.md).
package route

import (
	"context"
	"time"

	ai "github.com/notshekhar/helm/internal/ai"
	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/cost"
	"github.com/notshekhar/helm/internal/health"
	"github.com/notshekhar/helm/internal/limit"
	"github.com/notshekhar/helm/internal/lru"
	"github.com/notshekhar/helm/internal/policy"
	"github.com/notshekhar/helm/internal/snapshot"
	"github.com/notshekhar/helm/internal/upstream"
)

// Models builds a pigo model for an endpoint; *adapter.Factory in
// production.
type Models interface {
	LanguageModel(up upstream.Upstream, upstreamModel string) (provider.LanguageModel, error)
}

// Snapshots is the config in use; *snapshot.Holder in production.
type Snapshots interface {
	Current() *snapshot.Snapshot
}

// Sticky conversations: in memory, lost on restart (one cache miss each).
const (
	stickySize = 100_000
	stickyIdle = time.Hour
)

// Deps are what a Router is built from.
type Deps struct {
	Snapshots  Snapshots
	Models     Models
	Downloader ai.Downloader    // fetches file URLs an upstream can't
	Usage      UsageSink        // one event per attempt; nil = not recorded
	Inline     InlineSink       // inline policies seen; nil = not recorded
	Now        func() time.Time // the clock health, stickiness and usage run on
}

// Router routes calls. Safe for concurrent use.
type Router struct {
	Deps
	inline *policy.InlineCache
	health *health.Tracker
	limits *limit.Limiter
	sticky *lru.Cache[string, string] // conversation → endpoint id
}

// New returns a Router.
func New(d Deps) *Router {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Usage == nil {
		d.Usage = noUsage{}
	}
	if d.Inline == nil {
		d.Inline = noInline{}
	}
	return &Router{
		Deps:   d,
		inline: policy.NewInlineCache(),
		health: health.New(d.Now),
		limits: limit.New(d.Now),
		sticky: lru.New[string, string](stickySize, stickyIdle, d.Now),
	}
}

// Call is one request.
type Call struct {
	RequestID    string
	Surface      string // native | openai
	Caller       caller.ID
	Tenant       string // x-helm-tenant
	Conversation string // x-helm-conversation; "" = not sticky
	PolicyName   string // x-helm-policy
	PolicyHash   string // x-helm-policy-hash
	PolicyBody   []byte // the inline policy, when helm may not know the hash
	Narrow       *policy.Narrowing
	Model        string
	Options      provider.CallOptions
}

// Served says which endpoint answered, and prices what it used.
type Served struct {
	Model    catalog.ModelID
	Endpoint catalog.Endpoint
	Attempts []Attempt // failed before this one
	free     bool
	release  limit.Release // the upstream-limit hold, settled with real usage
	at       time.Time     // when the serving attempt started
	ttft     time.Duration // streams: how long until its first content
}

// Cost is what the serving endpoint charges us for tokens.
func (s Served) Cost(t cost.Tokens) catalog.MicroUSD {
	if s.free {
		return 0
	}
	return cost.Of(t, s.Endpoint.Price)
}

// Generate makes a non-streaming call: the first complete answer wins.
func (r *Router) Generate(ctx context.Context, call Call) (Served, *provider.GenerateResult, error) {
	p, err := r.prepare(call)
	if err != nil {
		return Served{}, nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, p.settings.Total)
	defer cancel()
	served, res, err := runAttempts(ctx, r, p, func(ctx context.Context, m provider.LanguageModel, opts provider.CallOptions) (*provider.GenerateResult, error) {
		return m.DoGenerate(ctx, opts)
	})
	if err == nil {
		served.release(usedTokens(res.Usage))
		r.emitServed(p, served, res.Usage, nil)
	}
	return served, res, err
}

// Stream starts a streaming call. It returns once an endpoint has produced
// its first content; earlier failures fall through to the next endpoint.
// After that, errors arrive as stream parts.
func (r *Router) Stream(ctx context.Context, call Call) (Served, <-chan provider.StreamPart, error) {
	p, err := r.prepare(call)
	if err != nil {
		return Served{}, nil, err
	}
	p.streaming = true
	ctx, cancel := context.WithTimeout(ctx, p.settings.Total)
	served, c, err := runAttempts(ctx, r, p, func(ctx context.Context, m provider.LanguageModel, opts provider.CallOptions) (*committed, error) {
		return firstContent(ctx, m, opts, p.settings.FirstToken)
	})
	if err != nil {
		cancel()
		return served, nil, err
	}
	return served, r.forward(ctx, c, p, served, cancel), nil
}

// usedTokens is what a call really cost an upstream's token budget.
func usedTokens(u provider.Usage) int {
	t := cost.FromUsage(u)
	return int(t.Input + t.Output)
}

// resolveFiles inlines any file URL m can't fetch itself.
func (r *Router) resolveFiles(ctx context.Context, m provider.LanguageModel, opts provider.CallOptions) (provider.CallOptions, error) {
	prompt, err := ai.ResolveFileURLs(ctx, m, opts.Prompt, r.Downloader)
	if err != nil {
		return opts, fail(ClassInvalidRequest, "%v", err)
	}
	opts.Prompt = prompt
	return opts, nil
}
