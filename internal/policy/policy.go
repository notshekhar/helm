// Package policy is helm's routing policy: JSON data that decides which
// endpoints may serve a request and in what order (docs/helm/policies.md).
// It knows the catalog and caller ceilings, nothing of HTTP or storage.
package policy

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/notshekhar/helm/internal/match"
)

// Policy is one parsed policy, named or inline.
type Policy struct {
	Name        string              `json:"name"`
	Description string              `json:"description,omitempty"`
	Callers     []string            `json:"callers,omitempty"` // named policies: who may use it; empty = any caller
	Models      []string            `json:"models"`
	Aliases     map[string][]string `json:"aliases,omitempty"`
	Deny        []Deny              `json:"deny,omitempty"`
	Rules       []Rule              `json:"rules,omitempty"`
	Defaults    Defaults            `json:"defaults,omitzero"`
}

// Deny drops endpoints before any rule. Each list it sets must match.
type Deny struct {
	Upstreams []string `json:"upstreams,omitempty"`
	Models    []string `json:"models,omitempty"`
	Endpoints []string `json:"endpoints,omitempty"`
	Tenant    string   `json:"tenant,omitempty"` // only for these tenants
}

// Rule decides order and behaviour for the requests it matches.
type Rule struct {
	Name      string          `json:"name"`
	Match     Match           `json:"match"`
	Strategy  string          `json:"strategy,omitempty"`  // priority (default), weighted, cheapest, fastest, least-used
	Endpoints []string        `json:"endpoints,omitempty"` // upstream ids in order; "*" = the rest
	Weights   map[string]int  `json:"weights,omitempty"`   // weighted: upstream id → share
	Sticky    string          `json:"sticky,omitempty"`    // "conversation" or "none"
	MaxPrice  *match.PriceCap `json:"maxPrice,omitempty"`
	Retry     *Retry          `json:"retry,omitempty"`
	Timeouts  *Timeouts       `json:"timeouts,omitempty"`
}

// Match selects requests. Empty matches everything.
type Match struct {
	Model      string   `json:"model,omitempty"`  // glob over the public model, or an alias name
	Tenant     string   `json:"tenant,omitempty"` // glob
	Needs      []string `json:"needs,omitempty"`  // tools, images, pdf, audio, reasoning
	MinContext int      `json:"minContext,omitempty"`
}

// Defaults apply to every rule that doesn't set its own.
type Defaults struct {
	Retry    *Retry    `json:"retry,omitempty"`
	Timeouts *Timeouts `json:"timeouts,omitempty"`
	// Narrowing lets requests narrow routing with their own `route`. Off by
	// default: a policy has to opt in to customers steering it.
	Narrowing bool `json:"narrowing,omitempty"`
}

// Retry says how many endpoints one request may try, and after which
// failure classes it moves to the next.
type Retry struct {
	MaxAttempts int      `json:"maxAttempts"`
	On          []string `json:"on,omitempty"`
}

// Timeouts bound one request (docs/helm/architecture.md#timeouts).
type Timeouts struct {
	FirstToken Duration `json:"firstToken,omitzero"`
	Idle       Duration `json:"idle,omitzero"`
	Total      Duration `json:"total,omitzero"`
}

// Duration reads "60s" / "15m".
type Duration time.Duration

// UnmarshalText implements encoding.TextUnmarshaler.
func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	*d = Duration(v)
	return err
}

// MarshalText implements encoding.TextMarshaler.
func (d Duration) MarshalText() ([]byte, error) { return []byte(time.Duration(d).String()), nil }

// ErrInvalid wraps every reason a policy is refused.
var ErrInvalid = errors.New("invalid policy")

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// Parse reads one policy. Unknown fields are refused: a misspelt "deny"
// silently ignored would route where the author said not to.
func Parse(data []byte) (*Policy, error) {
	var p Policy
	if err := json.Unmarshal(data, &p, json.RejectUnknownMembers(true)); err != nil {
		return nil, invalid("%v", err)
	}
	return &p, nil
}
