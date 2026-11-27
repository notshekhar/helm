package policy

import (
	"slices"
	"time"
)

// Settings are a rule's behaviour with the policy's and helm's defaults
// filled in.
type Settings struct {
	MaxAttempts int
	RetryOn     []string
	FirstToken  time.Duration
	Idle        time.Duration
	Total       time.Duration
	Sticky      bool
}

// RetriesOn reports whether a failure of class moves on to another endpoint.
func (s Settings) RetriesOn(class string) bool { return slices.Contains(s.RetryOn, class) }

// retryableClasses are the failure classes a policy may retry on — the
// upstream's trouble, never the request's (routing.md#error-classes).
var retryableClasses = []string{"rate_limit", "overloaded", "server", "timeout", "connect", "auth", "capability", "context_length"}

// helmDefaults apply when neither the rule nor the policy says.
var helmDefaults = Settings{
	MaxAttempts: 3,
	RetryOn:     retryableClasses,
	FirstToken:  60 * time.Second,
	Idle:        90 * time.Second,
	Total:       15 * time.Minute,
}

// settings resolves r against the policy's defaults. A nil rule is the
// implicit catch-all of a policy with no rules.
func (p *Policy) settings(r *Rule) Settings {
	s := helmDefaults
	applyRetry(&s, p.Defaults.Retry)
	applyTimeouts(&s, p.Defaults.Timeouts)
	if r != nil {
		applyRetry(&s, r.Retry)
		applyTimeouts(&s, r.Timeouts)
		s.Sticky = r.Sticky == "conversation"
	}
	return s
}

func applyRetry(s *Settings, r *Retry) {
	if r == nil {
		return
	}
	s.MaxAttempts = r.MaxAttempts
	if r.On != nil {
		s.RetryOn = r.On
	}
}

func applyTimeouts(s *Settings, t *Timeouts) {
	if t == nil {
		return
	}
	setIf(&s.FirstToken, t.FirstToken)
	setIf(&s.Idle, t.Idle)
	setIf(&s.Total, t.Total)
}

func setIf(dst *time.Duration, d Duration) {
	if d > 0 {
		*dst = time.Duration(d)
	}
}
