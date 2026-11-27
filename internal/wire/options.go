package wire

import (
	"encoding/json/jsontext"

	"github.com/notshekhar/helm/internal/ai/provider"
)

// Tool is a function tool the caller runs, or a provider tool
// ("anthropic.web_search") the upstream runs.
type Tool struct {
	Type            string                   `json:"type"` // function | provider
	Name            string                   `json:"name"`
	Description     string                   `json:"description,omitempty"`
	InputSchema     jsontext.Value           `json:"inputSchema,omitempty"`
	Strict          bool                     `json:"strict,omitempty"`
	ID              string                   `json:"id,omitempty"`
	Args            map[string]any           `json:"args,omitempty"`
	ProviderOptions provider.ProviderOptions `json:"providerOptions,omitempty"`
}

// ToolChoice is auto, none, required, or one named tool.
type ToolChoice struct {
	Type     string `json:"type"`
	ToolName string `json:"toolName,omitempty"`
}

// ResponseFormat asks for text or (schema-checked) JSON.
type ResponseFormat struct {
	Type        string         `json:"type"` // text | json
	Schema      jsontext.Value `json:"schema,omitempty"`
	Name        string         `json:"name,omitempty"`
	Description string         `json:"description,omitempty"`
}

// Reasoning is helm's one reasoning knob; adapters map it per provider.
type Reasoning struct {
	Effort string `json:"effort"`
}

func convertTools(tools []Tool) ([]provider.Tool, error) {
	out := make([]provider.Tool, 0, len(tools))
	for i, t := range tools {
		c, err := t.convert()
		if err != nil {
			return nil, invalid("tools[%d]: %v", i, err)
		}
		out = append(out, c)
	}
	return out, nil
}

func (t Tool) convert() (provider.Tool, error) {
	switch t.Type {
	case "function":
		schema, err := DecodeSchema(t.InputSchema)
		if err != nil || schema == nil {
			return nil, invalid("function tool %q needs an inputSchema", t.Name)
		}
		return provider.FunctionTool{Name: t.Name, Description: t.Description, InputSchema: schema,
			Strict: t.Strict, ProviderOptions: t.ProviderOptions}, nil
	case "provider":
		return provider.ProviderTool{ID: t.ID, Name: t.Name, Args: t.Args}, nil
	}
	return nil, invalid("unknown tool type %q", t.Type)
}

func (c *ToolChoice) convert() *provider.ToolChoice {
	if c == nil {
		return nil
	}
	return &provider.ToolChoice{Type: provider.ToolChoiceType(c.Type), ToolName: c.ToolName}
}

func (f *ResponseFormat) convert() (*provider.ResponseFormat, error) {
	if f == nil {
		return nil, nil
	}
	if f.Type != "text" && f.Type != "json" {
		return nil, invalid("responseFormat type %q", f.Type)
	}
	schema, err := DecodeSchema(f.Schema)
	if err != nil {
		return nil, invalid("responseFormat schema: %v", err)
	}
	return &provider.ResponseFormat{Type: f.Type, Schema: schema, Name: f.Name, Description: f.Description}, nil
}

// efforts maps the wire's effort names to pigo's; "off" is the AI SDK's
// "none".
var efforts = map[string]provider.ReasoningEffort{
	"":        provider.ReasoningDefault,
	"off":     provider.ReasoningNone,
	"minimal": provider.ReasoningMinimal,
	"low":     provider.ReasoningLow,
	"medium":  provider.ReasoningMedium,
	"high":    provider.ReasoningHigh,
	"xhigh":   provider.ReasoningXHigh,
}

func (r *Reasoning) convert() (provider.ReasoningEffort, error) {
	if r == nil {
		return provider.ReasoningDefault, nil
	}
	e, ok := efforts[r.Effort]
	if !ok {
		return "", invalid("reasoning effort %q", r.Effort)
	}
	return e, nil
}
