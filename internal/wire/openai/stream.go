package openai

import (
	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/wire"
)

// Chunker turns one stream's parts into chat.completion.chunk objects.
// It numbers tool calls in the order they start, and sends a whole call
// at once when the model streamed no pieces of it.
type Chunker struct {
	id, model string
	created   int64
	toolIndex map[string]int // tool call id → its index in the choice
	finish    provider.FinishReasonKind
}

func NewChunker(id string, created int64, model string) *Chunker {
	return &Chunker{id: id, created: created, model: model, toolIndex: map[string]int{}}
}

// Start is the first chunk: who is speaking.
func (c *Chunker) Start() Completion {
	return c.chunk(Delta{Role: "assistant"})
}

// Part converts one part; ok is false for parts with nothing to send.
func (c *Chunker) Part(part provider.StreamPart) (chunk Completion, ok bool) {
	switch p := part.(type) {
	case provider.TextDelta:
		return c.chunk(Delta{Content: &p.Delta}), true
	case provider.ReasoningDelta:
		return c.chunk(Delta{ReasoningContent: p.Delta}), true
	case provider.ToolInputStart:
		return c.toolChunk(c.newCall(p.ID, p.ToolName, "")), true
	case provider.ToolInputDelta:
		d := ToolCallDelta{Index: c.toolIndex[p.ID]}
		d.Function.Arguments = p.Delta
		return c.toolChunk(d), true
	case provider.ToolCall:
		if _, streamed := c.toolIndex[p.ToolCallID]; streamed {
			return Completion{}, false
		}
		return c.toolChunk(c.newCall(p.ToolCallID, p.ToolName, p.Input)), true
	case provider.Finish:
		c.finish = p.FinishReason.Unified
	}
	return Completion{}, false
}

// End is the last chunk: why it stopped, and the usage — always sent, as
// OpenRouter does, since products bill from it.
func (c *Chunker) End(s wire.Summary) Completion {
	reason := c.finish
	if s.Status != "ok" {
		reason = provider.FinishError
	}
	chunk := c.chunk(Delta{})
	chunk.Choices[0].FinishReason = FinishReason(reason)
	chunk.Usage = UsageOf(s)
	return chunk
}

func (c *Chunker) newCall(id, name, arguments string) ToolCallDelta {
	index := len(c.toolIndex)
	c.toolIndex[id] = index
	return toolCallDelta(index, id, name, arguments)
}

func (c *Chunker) toolChunk(d ToolCallDelta) Completion {
	return c.chunk(Delta{ToolCalls: []ToolCallDelta{d}})
}

func (c *Chunker) chunk(d Delta) Completion {
	return Completion{ID: c.id, Object: "chat.completion.chunk", Created: c.created, Model: c.model,
		Choices: []Choice{{Delta: &d}}}
}
