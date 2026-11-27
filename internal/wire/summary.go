package wire

import (
	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/cost"
)

// Summary is the `helm` event, always the last one on a stream (and the
// `helm` field of /v1/generate), on success, error and cancel alike, so a
// product settles billing from one place.
type Summary struct {
	Status               string      `json:"status"` // ok | error | cancelled | shutdown
	Model                string      `json:"model,omitempty"`
	Endpoint             string      `json:"endpoint,omitempty"`
	Attempts             []Attempt   `json:"attempts"`
	Usage                cost.Tokens `json:"usage"`
	UpstreamCostMicroUSD int64       `json:"upstreamCostMicroUsd"`
	TTFTMs               int64       `json:"ttftMs,omitempty"`
	DurationMs           int64       `json:"durationMs"`
}

// Attempt is one endpoint tried before the one that served.
type Attempt struct {
	Endpoint string `json:"endpoint"`
	Class    string `json:"class"`
	Message  string `json:"message,omitempty"`
	Ms       int64  `json:"ms"`
}

// StreamError is an `error` event's data.
type StreamError struct {
	Class     string `json:"class"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

// GenerateResponse is /v1/generate's body.
type GenerateResponse struct {
	Content          []OutPart                 `json:"content"`
	FinishReason     FinishReason              `json:"finishReason"`
	Usage            Usage                     `json:"usage"`
	ProviderMetadata provider.ProviderMetadata `json:"providerMetadata,omitempty"`
	Warnings         []provider.Warning        `json:"warnings,omitempty"`
	Helm             Summary                   `json:"helm"`
}
