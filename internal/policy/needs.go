package policy

import (
	"slices"
	"strings"

	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/catalog"
)

// Needs are what a request requires of an endpoint, read from the request
// itself, never from a header a caller could get wrong.
type Needs struct {
	Tools       bool
	Images      bool
	PDF         bool
	Audio       bool
	Reasoning   string // effort asked for; "" = none
	InputTokens int    // estimate
	MaxOutput   int
}

// imageTokenGuess is a rough per-image prompt cost; only big enough
// mistakes matter, since the estimate only rules out too-small contexts.
const imageTokenGuess = 1_000

// NeedsOf reads a call's needs.
func NeedsOf(opts provider.CallOptions) Needs {
	n := Needs{Tools: len(opts.Tools) > 0}
	if opts.MaxOutputTokens != nil {
		n.MaxOutput = int(*opts.MaxOutputTokens)
	}
	if opts.Reasoning != "" && opts.Reasoning != provider.ReasoningDefault && opts.Reasoning != provider.ReasoningNone {
		n.Reasoning = string(opts.Reasoning)
	}
	textBytes := 0
	for _, msg := range opts.Prompt {
		textBytes += n.scan(msg)
	}
	n.InputTokens += textBytes / 4
	return n
}

// scan notes the files in one message and returns its text length.
func (n *Needs) scan(msg provider.Message) int {
	bytes := 0
	visit := func(part any) {
		switch p := part.(type) {
		case provider.TextPart:
			bytes += len(p.Text)
		case provider.ReasoningPart:
			bytes += len(p.Text)
		case provider.FilePart:
			n.noteFile(p.MediaType)
		}
	}
	switch m := msg.(type) {
	case provider.SystemMessage:
		bytes += len(m.Content)
	case provider.UserMessage:
		for _, p := range m.Content {
			visit(p)
		}
	case provider.AssistantMessage:
		for _, p := range m.Content {
			visit(p)
		}
	}
	return bytes
}

func (n *Needs) noteFile(mediaType string) {
	switch {
	case strings.HasPrefix(mediaType, "image"):
		n.Images = true
		n.InputTokens += imageTokenGuess
	case mediaType == "application/pdf":
		n.PDF = true
	case strings.HasPrefix(mediaType, "audio"):
		n.Audio = true
	}
}

// has reports whether the request needs the named capability.
func (n Needs) has(name string) bool {
	switch name {
	case "tools":
		return n.Tools
	case "images":
		return n.Images
	case "pdf":
		return n.PDF
	case "audio":
		return n.Audio
	case "reasoning":
		return n.Reasoning != ""
	}
	return false
}

// assumedOutput stands in for a request that sets no output limit: a
// typical chat answer.
const assumedOutput = 1_000

// Tokens estimates the whole request, prompt and answer, for budgets.
func (n Needs) Tokens() int { return n.InputTokens + n.output() }

func (n Needs) output() int {
	if n.MaxOutput > 0 {
		return n.MaxOutput
	}
	return assumedOutput
}

var needNames = []string{"tools", "images", "pdf", "audio", "reasoning"}

// unmet names the first need ep can't meet, or "" when it meets them all.
func (n Needs) unmet(ep catalog.Endpoint) string {
	caps := ep.Caps
	switch {
	case n.Tools && !caps.Tools:
		return "tools"
	case n.Images && !slices.Contains(caps.Input, "image"):
		return "images"
	case n.PDF && !slices.Contains(caps.Input, "pdf"):
		return "pdf"
	case n.Audio && !slices.Contains(caps.Input, "audio"):
		return "audio"
	case n.Reasoning != "" && !slices.Contains(caps.ReasoningEfforts, n.Reasoning):
		return "reasoning:" + n.Reasoning
	case ep.Limits.Context > 0 && n.InputTokens+n.MaxOutput > ep.Limits.Context:
		return "context"
	}
	return ""
}
