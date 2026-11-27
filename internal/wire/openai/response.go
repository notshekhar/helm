package openai

import (
	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/wire"
)

// Completion is a non-streaming answer.
type Completion struct {
	ID      string   `json:"id"`
	Object  string   `json:"object"` // chat.completion
	Created int64    `json:"created"`
	Model   string   `json:"model"`
	Choices []Choice `json:"choices"`
	Usage   *Usage   `json:"usage,omitzero"`
}

type Choice struct {
	Index        int     `json:"index"`
	Message      *Delta  `json:"message,omitzero"`
	Delta        *Delta  `json:"delta,omitzero"` // omitempty would drop the last chunk's {}
	FinishReason *string `json:"finish_reason"`  // null until the last chunk
}

// Delta is a message, or the piece of one a chunk adds.
type Delta struct {
	Role             string          `json:"role,omitempty"`
	Content          *string         `json:"content,omitempty"`
	ReasoningContent string          `json:"reasoning_content,omitempty"` // as DeepSeek and oboe's API name it
	ToolCalls        []ToolCallDelta `json:"tool_calls,omitempty"`
}

type ToolCallDelta struct {
	Index    int    `json:"index"`
	ID       string `json:"id,omitempty"`
	Type     string `json:"type,omitempty"`
	Function struct {
		Name      string `json:"name,omitempty"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// Usage is OpenAI's, plus what OpenRouter and helm add: cost in US
// dollars (what the upstream charged us) and helm's summary.
type Usage struct {
	PromptTokens            int64         `json:"prompt_tokens"`
	CompletionTokens        int64         `json:"completion_tokens"`
	TotalTokens             int64         `json:"total_tokens"`
	PromptTokensDetails     promptDetails `json:"prompt_tokens_details"`
	CompletionTokensDetails outputDetails `json:"completion_tokens_details"`
	Cost                    float64       `json:"cost"`
	Helm                    wire.Summary  `json:"helm"`
}

type promptDetails struct {
	CachedTokens     int64 `json:"cached_tokens"`
	CacheWriteTokens int64 `json:"cache_write_tokens"`
}

type outputDetails struct {
	ReasoningTokens int64 `json:"reasoning_tokens"`
}

// UsageOf reports a finished call from helm's summary, which already
// holds the tokens counted for billing.
func UsageOf(s wire.Summary) *Usage {
	t := s.Usage
	return &Usage{
		PromptTokens:            t.Input,
		CompletionTokens:        t.Output,
		TotalTokens:             t.Input + t.Output,
		PromptTokensDetails:     promptDetails{CachedTokens: t.CacheRead, CacheWriteTokens: t.CacheWrite},
		CompletionTokensDetails: outputDetails{ReasoningTokens: t.Reasoning},
		Cost:                    float64(s.UpstreamCostMicroUSD) / 1_000_000,
		Helm:                    s,
	}
}

// finishReasons maps the AI SDK's unified reasons to OpenAI's.
var finishReasons = map[provider.FinishReasonKind]string{
	provider.FinishStop:          "stop",
	provider.FinishLength:        "length",
	provider.FinishContentFilter: "content_filter",
	provider.FinishToolCalls:     "tool_calls",
	provider.FinishError:         "error",
}

// FinishReason is OpenAI's name for r; anything else is "stop".
func FinishReason(r provider.FinishReasonKind) *string {
	s, ok := finishReasons[r]
	if !ok {
		s = "stop"
	}
	return &s
}

// CompletionOf converts a finished generate call.
func CompletionOf(id string, created int64, model string, res *provider.GenerateResult, s wire.Summary) Completion {
	msg := &Delta{Role: "assistant"}
	var text string
	for _, c := range res.Content {
		switch p := c.(type) {
		case provider.Text:
			text += p.Text
		case provider.Reasoning:
			msg.ReasoningContent += p.Text
		case provider.ToolCall:
			msg.ToolCalls = append(msg.ToolCalls, toolCallDelta(len(msg.ToolCalls), p.ToolCallID, p.ToolName, p.Input))
		}
	}
	msg.Content = &text
	return Completion{
		ID: id, Object: "chat.completion", Created: created, Model: model,
		Choices: []Choice{{Message: msg, FinishReason: FinishReason(res.FinishReason.Unified)}},
		Usage:   UsageOf(s),
	}
}

func toolCallDelta(index int, id, name, arguments string) ToolCallDelta {
	d := ToolCallDelta{Index: index, ID: id, Type: "function"}
	d.Function.Name, d.Function.Arguments = name, arguments
	return d
}
