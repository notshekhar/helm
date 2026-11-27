// Package openai is helm's OpenAI-compatible surface: the chat completions
// request in, pigo call options out, and pigo output back as completions
// and chunks. It's what oboe's public API and the market forward to
// (docs/helm/api.md#openai-compatible).
//
// Unknown request fields are ignored, unlike the native wire: OpenAI SDKs
// send many (user, metadata, parallel_tool_calls) and must keep working.
package openai

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"

	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/match"
	"github.com/notshekhar/helm/internal/policy"
	"github.com/notshekhar/helm/internal/wire"
)

// Request is a chat completions request, as far as helm reads it.
type Request struct {
	Model               string         `json:"model"`
	Messages            []Message      `json:"messages"`
	Tools               []Tool         `json:"tools,omitempty"`
	ToolChoice          jsontext.Value `json:"tool_choice,omitempty"`
	ResponseFormat      *Format        `json:"response_format,omitempty"`
	MaxTokens           *int64         `json:"max_tokens,omitempty"`
	MaxCompletionTokens *int64         `json:"max_completion_tokens,omitempty"`
	Temperature         *float64       `json:"temperature,omitempty"`
	TopP                *float64       `json:"top_p,omitempty"`
	FrequencyPenalty    *float64       `json:"frequency_penalty,omitempty"`
	PresencePenalty     *float64       `json:"presence_penalty,omitempty"`
	Stop                jsontext.Value `json:"stop,omitempty"`
	Seed                *int64         `json:"seed,omitempty"`
	Stream              bool           `json:"stream,omitempty"`
	ReasoningEffort     string         `json:"reasoning_effort,omitempty"`
	N                   *int           `json:"n,omitempty"`

	// Provider is OpenRouter's narrowing object; Policy an inline policy
	// whose hash helm may not know.
	Provider *Provider      `json:"provider,omitempty"`
	Policy   jsontext.Value `json:"policy,omitempty"`
}

// Tool is a function the caller runs.
type Tool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description,omitempty"`
		Parameters  jsontext.Value `json:"parameters,omitempty"`
		Strict      bool           `json:"strict,omitempty"`
	} `json:"function"`
}

// Format is response_format: text, json_object or json_schema.
type Format struct {
	Type       string `json:"type"`
	JSONSchema *struct {
		Name        string         `json:"name,omitempty"`
		Description string         `json:"description,omitempty"`
		Schema      jsontext.Value `json:"schema,omitempty"`
	} `json:"json_schema,omitempty"`
}

// Provider is the part of OpenRouter's `provider` object helm honours.
// Its other fields (allow_fallbacks, data_collection, …) are ignored:
// fallbacks are the policy's call.
type Provider struct {
	Order    []string `json:"order,omitempty"`
	Only     []string `json:"only,omitempty"`
	Ignore   []string `json:"ignore,omitempty"`
	Sort     string   `json:"sort,omitempty"`
	MaxPrice *struct {
		Prompt     *float64 `json:"prompt,omitempty"`
		Completion *float64 `json:"completion,omitempty"`
	} `json:"max_price,omitempty"`
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", wire.ErrInvalid, fmt.Sprintf(format, args...))
}

// Decode reads one request.
func Decode(r io.Reader) (Request, error) {
	var req Request
	if err := json.UnmarshalRead(r, &req); err != nil {
		return Request{}, invalid("%v", err)
	}
	switch {
	case req.Model == "":
		return Request{}, invalid("model is required")
	case len(req.Messages) == 0:
		return Request{}, invalid("messages is empty")
	case req.N != nil && *req.N != 1:
		return Request{}, invalid("n must be 1: helm returns one choice")
	}
	return req, nil
}

// CallOptions converts the request into what a pigo model takes.
func (r Request) CallOptions() (provider.CallOptions, error) {
	prompt, err := convertMessages(r.Messages)
	if err != nil {
		return provider.CallOptions{}, err
	}
	tools, err := convertTools(r.Tools)
	if err != nil {
		return provider.CallOptions{}, err
	}
	choice, err := convertToolChoice(r.ToolChoice)
	if err != nil {
		return provider.CallOptions{}, err
	}
	format, err := r.ResponseFormat.convert()
	if err != nil {
		return provider.CallOptions{}, err
	}
	stop, err := stringOrList(r.Stop)
	if err != nil {
		return provider.CallOptions{}, invalid("stop: %v", err)
	}
	effort, err := convertEffort(r.ReasoningEffort)
	if err != nil {
		return provider.CallOptions{}, err
	}
	maxTokens := r.MaxCompletionTokens
	if maxTokens == nil {
		maxTokens = r.MaxTokens
	}
	return provider.CallOptions{
		Prompt:           prompt,
		MaxOutputTokens:  maxTokens,
		Temperature:      r.Temperature,
		TopP:             r.TopP,
		FrequencyPenalty: r.FrequencyPenalty,
		PresencePenalty:  r.PresencePenalty,
		Seed:             r.Seed,
		StopSequences:    stop,
		ResponseFormat:   format,
		Tools:            tools,
		ToolChoice:       choice,
		Reasoning:        effort,
	}, nil
}

// Narrowing is the request's `provider` object as helm's narrowing; nil
// when it sent none.
func (r Request) Narrowing() *policy.Narrowing {
	p := r.Provider
	if p == nil {
		return nil
	}
	n := &policy.Narrowing{Only: p.Only, Ignore: p.Ignore, Order: p.Order, Sort: p.Sort}
	if p.MaxPrice != nil {
		n.MaxPrice = &match.PriceCap{InputPerMTok: p.MaxPrice.Prompt, OutputPerMTok: p.MaxPrice.Completion}
	}
	return n
}
