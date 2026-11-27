package wire

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/url"

	"github.com/notshekhar/helm/internal/ai/provider"
)

// Message is one prompt message. Content is a string for system messages
// and a list of parts for the rest, as in the AI SDK.
type Message struct {
	Role            string                   `json:"role"`
	Content         jsontext.Value           `json:"content"`
	ProviderOptions provider.ProviderOptions `json:"providerOptions,omitempty"`
}

// Part is every prompt part in one struct; Type says which fields apply.
type Part struct {
	Type string `json:"type"` // text, file, reasoning, tool-call, tool-result

	Text string `json:"text,omitempty"`

	MediaType string    `json:"mediaType,omitempty"`
	Filename  string    `json:"filename,omitempty"`
	Data      *FileData `json:"data,omitempty"`

	ToolCallID       string         `json:"toolCallId,omitempty"`
	ToolName         string         `json:"toolName,omitempty"`
	Input            jsontext.Value `json:"input,omitempty"`
	ProviderExecuted bool           `json:"providerExecuted,omitempty"`
	Output           *ToolOutput    `json:"output,omitempty"`

	ProviderOptions provider.ProviderOptions `json:"providerOptions,omitempty"`
}

// FileData is a file's content: exactly one of the three.
type FileData struct {
	Base64 string `json:"base64,omitempty"`
	URL    string `json:"url,omitempty"`
	Text   string `json:"text,omitempty"`
}

// ToolOutput is a tool result: text, json, error-text, error-json or
// execution-denied.
type ToolOutput struct {
	Type   string         `json:"type"`
	Value  jsontext.Value `json:"value,omitempty"`
	Reason string         `json:"reason,omitempty"`
}

func convertPrompt(msgs []Message) (provider.Prompt, error) {
	prompt := make(provider.Prompt, 0, len(msgs))
	for i, m := range msgs {
		pm, err := m.convert()
		if err != nil {
			return nil, invalid("prompt[%d]: %v", i, err)
		}
		prompt = append(prompt, pm)
	}
	return prompt, nil
}

func (m Message) convert() (provider.Message, error) {
	if m.Role == "system" {
		var text string
		if err := json.Unmarshal(m.Content, &text); err != nil {
			return nil, invalid("system content must be a string")
		}
		return provider.SystemMessage{Content: text, ProviderOptions: m.ProviderOptions}, nil
	}
	var parts []Part
	if err := json.Unmarshal(m.Content, &parts, json.RejectUnknownMembers(true)); err != nil {
		return nil, invalid("content: %v", err)
	}
	switch m.Role {
	case "user":
		return convertParts(parts, m.userPart, func(ps []provider.UserPart) provider.Message {
			return provider.UserMessage{Content: ps, ProviderOptions: m.ProviderOptions}
		})
	case "assistant":
		return convertParts(parts, m.assistantPart, func(ps []provider.AssistantPart) provider.Message {
			return provider.AssistantMessage{Content: ps, ProviderOptions: m.ProviderOptions}
		})
	case "tool":
		return convertParts(parts, m.toolPart, func(ps []provider.ToolPart) provider.Message {
			return provider.ToolMessage{Content: ps, ProviderOptions: m.ProviderOptions}
		})
	}
	return nil, invalid("unknown role %q", m.Role)
}

// convertParts converts each part with one, then wraps them in a message.
func convertParts[P any](parts []Part, one func(Part) (P, error), wrap func([]P) provider.Message) (provider.Message, error) {
	out := make([]P, 0, len(parts))
	for i, p := range parts {
		c, err := one(p)
		if err != nil {
			return nil, invalid("content[%d]: %v", i, err)
		}
		out = append(out, c)
	}
	return wrap(out), nil
}

func (m Message) userPart(p Part) (provider.UserPart, error) {
	switch p.Type {
	case "text":
		return provider.TextPart{Text: p.Text, ProviderOptions: p.ProviderOptions}, nil
	case "file":
		return p.file()
	}
	return nil, invalid("a user message can't hold a %q part", p.Type)
}

func (m Message) assistantPart(p Part) (provider.AssistantPart, error) {
	switch p.Type {
	case "text":
		return provider.TextPart{Text: p.Text, ProviderOptions: p.ProviderOptions}, nil
	case "file":
		return p.file()
	case "reasoning":
		return provider.ReasoningPart{Text: p.Text, ProviderOptions: p.ProviderOptions}, nil
	case "tool-call":
		var input any
		if err := json.Unmarshal(p.Input, &input); err != nil {
			return nil, invalid("tool-call input: %v", err)
		}
		return provider.ToolCallPart{ToolCallID: p.ToolCallID, ToolName: p.ToolName, Input: input,
			ProviderExecuted: p.ProviderExecuted, ProviderOptions: p.ProviderOptions}, nil
	case "tool-result":
		return p.toolResult()
	}
	return nil, invalid("an assistant message can't hold a %q part", p.Type)
}

func (m Message) toolPart(p Part) (provider.ToolPart, error) {
	if p.Type != "tool-result" {
		return nil, invalid("a tool message can't hold a %q part", p.Type)
	}
	return p.toolResult()
}

func (p Part) file() (provider.FilePart, error) {
	if p.Data == nil || p.MediaType == "" {
		return provider.FilePart{}, invalid("a file needs data and mediaType")
	}
	data, err := p.Data.convert()
	if err != nil {
		return provider.FilePart{}, err
	}
	return provider.FilePart{Data: data, MediaType: p.MediaType, Filename: p.Filename,
		ProviderOptions: p.ProviderOptions}, nil
}

func (d FileData) convert() (provider.FileData, error) {
	set := 0
	for _, s := range []string{d.Base64, d.URL, d.Text} {
		if s != "" {
			set++
		}
	}
	if set != 1 {
		return nil, invalid("file data needs exactly one of base64, url, text")
	}
	switch {
	case d.Base64 != "":
		return provider.FileDataBytes{Base64: d.Base64}, nil
	case d.Text != "":
		return provider.FileDataText{Text: d.Text}, nil
	}
	u, err := url.Parse(d.URL)
	if err != nil || u.Scheme == "" {
		return nil, invalid("file url %q", d.URL)
	}
	return provider.FileDataURL{URL: u}, nil
}

func (p Part) toolResult() (provider.ToolResultPart, error) {
	if p.Output == nil {
		return provider.ToolResultPart{}, invalid("tool-result needs an output")
	}
	out, err := p.Output.convert()
	if err != nil {
		return provider.ToolResultPart{}, err
	}
	return provider.ToolResultPart{ToolCallID: p.ToolCallID, ToolName: p.ToolName, Output: out,
		ProviderOptions: p.ProviderOptions}, nil
}

func (o ToolOutput) convert() (provider.ToolResultOutput, error) {
	switch o.Type {
	case "text", "error-text":
		var s string
		if err := json.Unmarshal(o.Value, &s); err != nil {
			return nil, invalid("%s output value must be a string", o.Type)
		}
		if o.Type == "text" {
			return provider.ToolOutputText{Value: s}, nil
		}
		return provider.ToolOutputErrorText{Value: s}, nil
	case "json", "error-json":
		var v any
		if err := json.Unmarshal(o.Value, &v); err != nil {
			return nil, invalid("%s output value: %v", o.Type, err)
		}
		if o.Type == "json" {
			return provider.ToolOutputJSON{Value: v}, nil
		}
		return provider.ToolOutputErrorJSON{Value: v}, nil
	case "execution-denied":
		return provider.ToolOutputExecutionDenied{Reason: o.Reason}, nil
	}
	return nil, invalid("unknown tool output type %q", o.Type)
}
