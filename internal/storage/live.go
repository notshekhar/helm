package storage

import (
	"maps"
	"slices"
	"sort"
	"time"
)

// Live totals are kept per upstream per minute; every adapter buckets
// time to first token the same way, so the dashboard reads the same
// quantiles whatever the database.

// TTFTBounds are the time-to-first-token buckets in ms: bucket 0 is under
// 100 ms, bucket i is [TTFTBounds[i-1], TTFTBounds[i]), the last is 20 s
// and over. Roughly ×1.5 apart, so a p95 is within one step.
var TTFTBounds = []int32{100, 200, 300, 500, 750, 1000, 1500, 2000, 3000, 5000, 8000, 13000, 20000}

// MinuteRetention is how long per-minute totals are kept; the daily ones
// hold the long view. Upkeep drops older minutes.
const MinuteRetention = 7 * 24 * time.Hour

// TTFTBucket is the bucket ms falls in: how many bounds are at or below it
// (Postgres's width_bucket).
func TTFTBucket(ms int64) int {
	return sort.Search(len(TTFTBounds), func(i int) bool { return int64(TTFTBounds[i]) > ms })
}

// LiveSums adds up one upstream's minutes for UsageLive.
type LiveSums map[string]*liveSum

type liveSum struct {
	attempts, errors int64
	ttft             map[int]int64 // bucket → attempts
}

// Add counts one minute row of an upstream.
func (s LiveSums) Add(upstream string, attempts, errors int64, ttft map[int]int64) {
	sum, ok := s[upstream]
	if !ok {
		sum = &liveSum{ttft: map[int]int64{}}
		s[upstream] = sum
	}
	sum.attempts += attempts
	sum.errors += errors
	for b, n := range ttft {
		sum.ttft[b] += n
	}
}

// Rows are the totals per upstream, by name, over a window of minutes.
func (s LiveSums) Rows(minutes float64) []UpstreamLive {
	minutes = max(minutes, 1)
	out := make([]UpstreamLive, 0, len(s))
	for _, upstream := range slices.Sorted(maps.Keys(s)) {
		sum := s[upstream]
		out = append(out, UpstreamLive{Upstream: upstream, Attempts: sum.attempts, Errors: sum.errors,
			PerMinute: float64(sum.attempts) / minutes, P50ms: Quantile(sum.ttft, 0.50), P95ms: Quantile(sum.ttft, 0.95)})
	}
	return out
}

// Quantile is the bucket bound where q of the counted attempts are at or
// below it; 0 with nothing counted.
func Quantile(buckets map[int]int64, q float64) int32 {
	var total int64
	for _, n := range buckets {
		total += n
	}
	if total == 0 {
		return 0
	}
	need, seen := int64(float64(total)*q+0.5), int64(0)
	for b := 0; b <= len(TTFTBounds); b++ {
		if seen += buckets[b]; seen >= need {
			return TTFTBounds[min(b, len(TTFTBounds)-1)]
		}
	}
	return TTFTBounds[len(TTFTBounds)-1]
}
