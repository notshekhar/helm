// Package usage records what every attempt used and what it cost us, and
// gets it into Postgres without ever slowing a request: batched, spilled
// to disk while Postgres is away, replayed when it's back
// (docs/helm/usage.md).
package usage

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"time"
)

// Event is one attempt. A request that hit a 429 and then succeeded is two.
type Event struct {
	ID            string    `json:"id"` // uuid v7; inserting the same id twice keeps one
	RequestID     string    `json:"requestId"`
	Attempt       int       `json:"attempt"` // 1, 2, …
	Final         bool      `json:"final"`   // the attempt that served, or the last one tried
	Caller        string    `json:"caller"`
	Tenant        string    `json:"tenant"`
	Policy        string    `json:"policy"`                 // name, or an inline policy's label
	PolicyVersion int64     `json:"policyVersion,omitzero"` // named policies, once they're versioned
	PolicyHash    string    `json:"policyHash,omitempty"`   // inline policies
	Model         string    `json:"model"`                  // as asked for
	ServedModel   string    `json:"servedModel"`            // differs only for aliases
	Upstream      string    `json:"upstream"`
	Endpoint      string    `json:"endpoint"`
	UpstreamModel string    `json:"upstreamModel"`
	Surface       string    `json:"surface"` // native | openai
	Status        string    `json:"status"`  // ok | error | cancelled
	ErrorClass    string    `json:"errorClass,omitempty"`
	ErrorMsg      string    `json:"errorMsg,omitempty"` // the upstream's message, truncated; never prompt content
	CreatedAt     time.Time `json:"createdAt"`

	InputTokens       int64 `json:"inputTokens"`
	OutputTokens      int64 `json:"outputTokens"`
	CachedInputTokens int64 `json:"cachedInputTokens"`
	CacheWriteTokens  int64 `json:"cacheWriteTokens"`
	ReasoningTokens   int64 `json:"reasoningTokens"`

	CostMicroUSD         int64  `json:"costMicroUsd"`                  // helm's price × tokens
	ReportedCostMicroUSD *int64 `json:"reportedCostMicroUsd,omitzero"` // what the upstream said it charged
	TTFTMs               int64  `json:"ttftMs,omitzero"`
	DurationMs           int64  `json:"durationMs"`
}

// maxErrorMsg keeps one bad upstream from writing essays into the ledger.
const maxErrorMsg = 500

// Truncate cuts an upstream's error message to what's worth keeping.
func Truncate(msg string) string {
	if len(msg) <= maxErrorMsg {
		return msg
	}
	return msg[:maxErrorMsg] + "…"
}

// NewID returns a uuid v7: time-ordered, so new rows land at the end of
// the primary key index instead of all over it.
func NewID(now time.Time) string {
	var b [16]byte
	rand.Read(b[6:])
	binary.BigEndian.PutUint64(b[:8], uint64(now.UnixMilli())<<16|uint64(binary.BigEndian.Uint16(b[6:8])))
	b[6] = 0x70 | b[6]&0x0f // version 7
	b[8] = 0x80 | b[8]&0x3f // RFC 9562 variant
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}
