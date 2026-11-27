package route

import (
	"math"
	"time"

	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/cost"
	"github.com/notshekhar/helm/internal/usage"
)

// UsageSink takes one event per attempt; *usage.Writer in production. It
// must never block a request.
type UsageSink interface {
	Emit(usage.Event)
}

type noUsage struct{}

func (noUsage) Emit(usage.Event) {}

// emitFailed records the attempts that failed. When the call failed as a
// whole, the last of them is its final attempt.
func (r *Router) emitFailed(p *prepared, failed []Attempt, callFailed bool) {
	for i, a := range failed {
		e := r.event(p, i+1, callFailed && i == len(failed)-1, a.ep, a.at)
		e.Status, e.ErrorClass, e.ErrorMsg = "error", string(a.Class), usage.Truncate(a.Message)
		if a.Class == ClassCancelled {
			e.Status = "cancelled"
		}
		e.DurationMs = a.Took.Milliseconds()
		r.Usage.Emit(e)
	}
}

// emitServed records the attempt that served, once its usage is known.
// failure is set when a committed stream broke or was cut off.
func (r *Router) emitServed(p *prepared, s Served, u provider.Usage, failure *Error) {
	e := r.event(p, len(s.Attempts)+1, true, s.Endpoint, s.at)
	e.Status = "ok"
	if failure != nil {
		e.Status, e.ErrorClass, e.ErrorMsg = "error", string(failure.Class), usage.Truncate(failure.Message)
		if failure.Class == ClassCancelled {
			e.Status = "cancelled"
		}
	}
	t := cost.FromUsage(u)
	e.InputTokens, e.OutputTokens, e.CachedInputTokens, e.CacheWriteTokens, e.ReasoningTokens =
		t.Input, t.Output, t.CacheRead, t.CacheWrite, t.Reasoning
	e.CostMicroUSD = int64(s.Cost(t))
	e.ReportedCostMicroUSD = reportedCost(u)
	e.TTFTMs = s.ttft.Milliseconds()
	e.DurationMs = r.Now().Sub(s.at).Milliseconds()
	r.Usage.Emit(e)
}

func (r *Router) event(p *prepared, n int, final bool, ep catalog.Endpoint, at time.Time) usage.Event {
	return usage.Event{
		ID: usage.NewID(at), RequestID: p.call.RequestID, Attempt: n, Final: final,
		Caller: string(p.call.Caller), Tenant: p.call.Tenant, Policy: p.policy, PolicyHash: p.call.PolicyHash,
		Model: p.call.Model, ServedModel: string(ep.Model), Upstream: ep.Upstream, Endpoint: ep.ID(),
		UpstreamModel: ep.UpstreamModel, Surface: p.call.Surface, CreatedAt: at,
	}
}

// reportedCost reads what the upstream said it charged (OpenRouter's
// usage.cost, in USD), for reconciling helm's prices.
func reportedCost(u provider.Usage) *int64 {
	usd, ok := u.Raw["cost"].(float64)
	if !ok {
		return nil
	}
	micro := int64(math.Round(usd * 1_000_000))
	return &micro
}
