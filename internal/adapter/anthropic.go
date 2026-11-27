package adapter

import (
	"github.com/notshekhar/helm/internal/ai/providers/anthropic"
	"github.com/notshekhar/helm/internal/upstream"
)

// newAnthropic serves Anthropic's Messages API: Anthropic direct, and prox
// for Claude, where cache-control markers must survive. The base URL has no
// /v1 (https://api.anthropic.com); pigo adds /v1/messages.
func newAnthropic(up upstream.Upstream, apiKey string) models {
	return anthropic.New(anthropic.Options{
		Name:    up.ID,
		BaseURL: up.BaseURL,
		APIKey:  apiKey,
		Retry:   noRetries,
	})
}
