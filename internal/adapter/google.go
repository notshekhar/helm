package adapter

import (
	"github.com/notshekhar/helm/internal/ai/providers/google"
	"github.com/notshekhar/helm/internal/upstream"
)

// newGoogle serves the Gemini API direct. The base URL carries the API
// version: https://generativelanguage.googleapis.com/v1beta. Its
// providerOptions key is always "google".
func newGoogle(up upstream.Upstream, apiKey string) models {
	return google.New(google.Options{
		BaseURL: up.BaseURL,
		APIKey:  apiKey,
		Retry:   noRetries,
	})
}
