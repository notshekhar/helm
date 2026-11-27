package route

import (
	"math/rand/v2"
	"time"
)

// stats is what the live strategies read: health's latency and the
// limiter's load (policy.Stats).
type stats struct{ r *Router }

func (s stats) TTFT(endpoint string) (time.Duration, bool) { return s.r.health.TTFT(endpoint) }
func (s stats) Load(upstream string) float64               { return s.r.limits.Load(upstream) }
func (s stats) Rand() float64                              { return rand.Float64() }
