package adapter

import (
	"time"

	"github.com/notshekhar/helm/internal/ai/providers/openaicompat"
	"github.com/notshekhar/helm/internal/ai/providerutil"
	"github.com/notshekhar/helm/internal/upstream"
)

// noRetries leaves retrying to helm's attempt loop, which also decides on
// fallback (routing.md); pigo retrying inside one attempt would hide the
// failure from it. pigo reads an all-zero RetryConfig as "use the default",
// so the delay is set only to say "this is deliberate".
var noRetries = providerutil.RetryConfig{MaxRetries: 0, InitialDelay: time.Second}

// newOpenAICompat serves any OpenAI-style gateway: openrouter, vercel,
// groq, inception. The upstream id is the providerOptions key, so a caller's
// providerOptions.openrouter reaches only the openrouter upstream.
func newOpenAICompat(up upstream.Upstream, apiKey string) models {
	return openaicompat.New(openaicompat.Options{
		Name:    up.ID,
		BaseURL: up.BaseURL,
		APIKey:  apiKey,
		Retry:   noRetries,
	})
}
