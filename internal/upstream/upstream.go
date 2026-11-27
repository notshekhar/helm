// Package upstream describes the provider accounts helm holds: where each
// one lives, how to reach it, and where its model list comes from.
package upstream

import (
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Upstream is one account with one provider. Two keys for one provider are
// two upstreams.
type Upstream struct {
	ID         string  `json:"id"`                   // "openrouter"
	Adapter    string  `json:"adapter"`              // wire format: "openaicompat"
	BaseURL    string  `json:"baseURL"`              // "https://openrouter.ai/api/v1"
	Credential string  `json:"credential"`           // a reference, never a key: "env:OPENROUTER_API_KEY" or "stored:openrouter"
	CatalogKey string  `json:"catalogKey,omitempty"` // models.dev provider listing its models
	Free       bool    `json:"free,omitempty"`       // subscriptions (prox): endpoints cost 0
	Options    Options `json:"options,omitzero"`
	Limits     Limits  `json:"limits,omitzero"`
	Enabled    bool    `json:"-"` // set from the database; seeds start enabled
}

// Options tune the adapter for one upstream.
type Options struct {
	// Reasoning names how helm's effort knob reaches this upstream
	// (adapter/options.go): "openrouter", "effort", "native" or "none".
	// Empty takes the adapter's: "effort" for openaicompat, "native" for
	// the rest.
	Reasoning string `json:"reasoning,omitempty"`
	// ReportCost asks the upstream to report what each call cost
	// (OpenRouter's usage.include), so helm can check its own prices.
	ReportCost bool `json:"reportCost,omitempty"`
}

// Limits cap what helm sends one upstream; 0 = unlimited
// (routing.md#upstream-limits).
type Limits struct {
	Concurrency int `json:"concurrency,omitempty"` // requests in flight
	RPM         int `json:"rpm,omitempty"`         // requests per minute
	TPM         int `json:"tpm,omitempty"`         // tokens per minute
}

// knownAdapters grows as adapters land; an upstream naming another one is
// refused rather than failing at its first request.
var knownAdapters = []string{"openaicompat", "anthropic", "google", "openairesponses"}

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// Validate checks an upstream is usable before it's stored.
func (u Upstream) Validate() error {
	if !idPattern.MatchString(u.ID) {
		return fmt.Errorf("upstream %q: id must be lower-case letters, digits and dashes", u.ID)
	}
	if !slices.Contains(knownAdapters, u.Adapter) {
		return fmt.Errorf("upstream %s: unknown adapter %q (known: %s)", u.ID, u.Adapter, strings.Join(knownAdapters, ", "))
	}
	if parsed, err := url.Parse(u.BaseURL); err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return fmt.Errorf("upstream %s: base URL %q must be an http(s) URL", u.ID, u.BaseURL)
	}
	envRef := strings.HasPrefix(u.Credential, "env:") && len(u.Credential) > len("env:")
	// A stored key belongs to its own upstream: it's sealed to that row.
	if !envRef && u.Credential != "stored:"+u.ID {
		return fmt.Errorf("upstream %s: credential must be env:NAME or stored:%s", u.ID, u.ID)
	}
	return nil
}

//go:embed seed.json
var defaultSeed []byte

// DefaultSeed is what `helm migrate` puts in an empty upstreams table: the
// four upstreams oboe uses today.
func DefaultSeed() ([]Upstream, error) {
	return ParseSeed(defaultSeed)
}

// ParseSeed reads a JSON list of upstreams and validates every one.
func ParseSeed(data []byte) ([]Upstream, error) {
	var ups []Upstream
	if err := json.Unmarshal(data, &ups, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("upstream seed: %w", err)
	}
	seen := map[string]bool{}
	for i := range ups {
		if err := ups[i].Validate(); err != nil {
			return nil, err
		}
		if seen[ups[i].ID] {
			return nil, fmt.Errorf("upstream seed: %s listed twice", ups[i].ID)
		}
		seen[ups[i].ID] = true
		ups[i].Enabled = true
	}
	return ups, nil
}
