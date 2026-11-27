package policy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/notshekhar/helm/internal/lru"
)

// inlineCacheSize is far more distinct inline policies than our products
// will ever send; the cache exists so validation runs once, not per request.
const inlineCacheSize = 1000

// InlineCache holds the inline policies helm has checked, by hash.
type InlineCache struct {
	cache *lru.Cache[inlineKey, *Policy]
}

// inlineKey includes the snapshot version: a policy checked against one
// config is checked again against the next.
type inlineKey struct {
	hash    string
	version int64
}

func NewInlineCache() *InlineCache {
	return &InlineCache{cache: lru.New[inlineKey, *Policy](inlineCacheSize, 0, time.Now)}
}

var (
	ErrHashUnknown  = errors.New("policy hash unknown: resend with the policy body")
	ErrHashMismatch = errors.New("the policy body doesn't match its hash")
)

// Get returns the inline policy with this hash, checking and caching body
// when helm hasn't seen the hash under this snapshot. fresh says the body
// was checked just now rather than found in the cache. An invalid policy
// is never cached, so a fixed one is accepted on the next request.
func (c *InlineCache) Get(hash string, body []byte, version int64, validate func(*Policy) error) (p *Policy, fresh bool, err error) {
	key := inlineKey{hash: hash, version: version}
	if p, ok := c.cache.Get(key); ok {
		return p, false, nil
	}
	if len(body) == 0 {
		return nil, false, ErrHashUnknown
	}
	got, err := Hash(body)
	if err != nil {
		return nil, false, invalid("%v", err)
	}
	if got != hash {
		return nil, false, fmt.Errorf("%w: %w (got %s)", ErrInvalid, ErrHashMismatch, got)
	}
	if p, err = Parse(body); err != nil {
		return nil, false, err
	}
	if err := validate(p); err != nil {
		return nil, false, err
	}
	c.cache.Put(key, p)
	return p, true, nil
}

// Hash is "sha256:<hex>" of the policy's canonical JSON: object keys
// sorted, no whitespace. @helm/client computes the same.
func Hash(body []byte) (string, error) {
	var tree any
	if err := json.Unmarshal(body, &tree); err != nil {
		return "", err
	}
	canonical, err := json.Marshal(tree, json.Deterministic(true))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}
