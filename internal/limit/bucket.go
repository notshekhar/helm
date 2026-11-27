package limit

import "time"

// bucket is a token bucket that refills continuously up to its size.
// Taking more than is there reserves the debt: later takers wait behind it,
// so a burst can't starve one caller forever.
type bucket struct {
	size   float64
	perSec float64
	tokens float64
	last   time.Time
}

func newBucket(perMinute int, now time.Time) *bucket {
	return &bucket{size: float64(perMinute), perSec: float64(perMinute) / 60, tokens: float64(perMinute), last: now}
}

// take removes n and returns how long until the bucket is back in credit.
func (b *bucket) take(n float64, now time.Time) time.Duration {
	b.refill(now)
	b.tokens -= n
	if b.tokens >= 0 {
		return 0
	}
	return time.Duration(-b.tokens / b.perSec * float64(time.Second))
}

// give returns n (an estimate that was too high, or a take abandoned).
// A negative n charges more (an estimate that was too low).
func (b *bucket) give(n float64, now time.Time) {
	b.refill(now)
	b.tokens = min(b.size, b.tokens+n)
}

func (b *bucket) refill(now time.Time) {
	b.tokens = min(b.size, b.tokens+now.Sub(b.last).Seconds()*b.perSec)
	b.last = now
}
