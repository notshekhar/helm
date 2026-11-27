package adapter

import (
	"github.com/notshekhar/helm/internal/ai/providers/openairesponses"
	"github.com/notshekhar/helm/internal/upstream"
)

// newOpenAIResponses serves OpenAI's Responses API (OpenAI direct, and
// prox for Codex models): the API that takes reasoning effort together
// with tools. The base URL is https://api.openai.com/v1.
func newOpenAIResponses(up upstream.Upstream, apiKey string) models {
	return openairesponses.New(openairesponses.Options{
		Name:    up.ID,
		BaseURL: up.BaseURL,
		APIKey:  apiKey,
		Retry:   noRetries,
	})
}
