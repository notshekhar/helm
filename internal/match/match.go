// Package match holds the two filters policies and caller ceilings share:
// globs over ids ("anthropic/*") and price caps.
package match

import (
	"strings"

	"github.com/notshekhar/helm/internal/catalog"
)

// Glob reports whether s matches pattern, where "*" stands for any run of
// characters — slashes included, so "*" alone matches every model id.
func Glob(pattern, s string) bool {
	first, rest, wild := strings.Cut(pattern, "*")
	if !wild {
		return pattern == s
	}
	if !strings.HasPrefix(s, first) {
		return false
	}
	s = s[len(first):]
	for {
		if Glob(rest, s) {
			return true
		}
		if s == "" {
			return false
		}
		s = s[1:]
	}
}

// Any reports whether s matches one of patterns.
func Any(patterns []string, s string) bool {
	for _, p := range patterns {
		if Glob(p, s) {
			return true
		}
	}
	return false
}

// IsGlob reports whether pattern has a wildcard.
func IsGlob(pattern string) bool { return strings.Contains(pattern, "*") }

// PriceCap drops endpoints that cost more than this, in USD per million
// tokens. A nil field doesn't cap.
type PriceCap struct {
	InputPerMTok  *float64 `json:"inputPerMTok,omitempty"`
	OutputPerMTok *float64 `json:"outputPerMTok,omitempty"`
}

// Allows reports whether p is within the cap. A nil cap allows everything.
func (c *PriceCap) Allows(p catalog.Price) bool {
	if c == nil {
		return true
	}
	return within(c.InputPerMTok, p.Input) && within(c.OutputPerMTok, p.Output)
}

func within(capUSD *float64, price catalog.MicroUSD) bool {
	return capUSD == nil || float64(price) <= *capUSD*1_000_000
}
