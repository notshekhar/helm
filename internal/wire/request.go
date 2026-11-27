// Package wire is helm's native JSON wire format, version 1: the request a
// caller sends and the parts helm streams back. It mirrors the AI SDK's
// LanguageModelV3 shapes so @helm/client is a near-copy, and converts to and
// from pigo's types. See docs/helm/api.md#native-wire-v1.
package wire

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"

	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/policy"
)

// Version is the wire version this build speaks.
const Version = 1

// Request is one call: which model, and everything the model needs.
type Request struct {
	V      int       `json:"v"`
	Model  string    `json:"model"`
	Prompt []Message `json:"prompt"`

	Tools      []Tool      `json:"tools,omitempty"`
	ToolChoice *ToolChoice `json:"toolChoice,omitempty"`

	MaxOutputTokens  *int64          `json:"maxOutputTokens,omitempty"`
	Temperature      *float64        `json:"temperature,omitempty"`
	TopP             *float64        `json:"topP,omitempty"`
	TopK             *int64          `json:"topK,omitempty"`
	PresencePenalty  *float64        `json:"presencePenalty,omitempty"`
	FrequencyPenalty *float64        `json:"frequencyPenalty,omitempty"`
	StopSequences    []string        `json:"stopSequences,omitempty"`
	Seed             *int64          `json:"seed,omitempty"`
	ResponseFormat   *ResponseFormat `json:"responseFormat,omitempty"`
	Reasoning        *Reasoning      `json:"reasoning,omitempty"`

	ProviderOptions provider.ProviderOptions `json:"providerOptions,omitempty"`

	// Route narrows the endpoints, if the policy allows it. Policy carries
	// an inline policy when helm may not know its hash; it stays raw JSON
	// because its hash is taken over exactly what was sent.
	Route  *policy.Narrowing `json:"route,omitempty"`
	Policy jsontext.Value    `json:"policy,omitempty"`
}

// ErrInvalid wraps every reason a request is refused, so the server can
// answer 400 for all of them.
var ErrInvalid = errors.New("invalid request")

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// Decode reads one request. Unknown fields are refused: a misspelt option
// silently ignored would be a wrong answer nobody notices.
func Decode(r io.Reader) (Request, error) {
	var req Request
	if err := json.UnmarshalRead(r, &req, json.RejectUnknownMembers(true)); err != nil {
		return Request{}, invalid("%v", err)
	}
	if req.V != Version {
		return Request{}, invalid("wire version %d, this helm speaks %d", req.V, Version)
	}
	if req.Model == "" {
		return Request{}, invalid("model is required")
	}
	if len(req.Prompt) == 0 {
		return Request{}, invalid("prompt is empty")
	}
	return req, nil
}

// CallOptions converts the request into what a pigo model takes.
func (r Request) CallOptions() (provider.CallOptions, error) {
	prompt, err := convertPrompt(r.Prompt)
	if err != nil {
		return provider.CallOptions{}, err
	}
	tools, err := convertTools(r.Tools)
	if err != nil {
		return provider.CallOptions{}, err
	}
	format, err := r.ResponseFormat.convert()
	if err != nil {
		return provider.CallOptions{}, err
	}
	effort, err := r.Reasoning.convert()
	if err != nil {
		return provider.CallOptions{}, err
	}
	return provider.CallOptions{
		Prompt:           prompt,
		MaxOutputTokens:  r.MaxOutputTokens,
		Temperature:      r.Temperature,
		TopP:             r.TopP,
		TopK:             r.TopK,
		PresencePenalty:  r.PresencePenalty,
		FrequencyPenalty: r.FrequencyPenalty,
		Seed:             r.Seed,
		StopSequences:    r.StopSequences,
		ResponseFormat:   format,
		Tools:            tools,
		ToolChoice:       r.ToolChoice.convert(),
		Reasoning:        effort,
		ProviderOptions:  r.ProviderOptions,
	}, nil
}
