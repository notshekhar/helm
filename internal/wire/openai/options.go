package openai

import (
	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/wire"
)

func convertTools(tools []Tool) ([]provider.Tool, error) {
	out := make([]provider.Tool, 0, len(tools))
	for i, t := range tools {
		if t.Type != "function" {
			return nil, invalid("tools[%d]: only function tools are supported", i)
		}
		params := t.Function.Parameters
		if len(params) == 0 {
			params = jsontext.Value(`{"type":"object","properties":{}}`)
		}
		schema, err := wire.DecodeSchema(params)
		if err != nil {
			return nil, invalid("tools[%d] parameters: %v", i, err)
		}
		out = append(out, provider.FunctionTool{Name: t.Function.Name, Description: t.Function.Description,
			InputSchema: schema, Strict: t.Function.Strict})
	}
	return out, nil
}

// convertToolChoice reads "auto" | "none" | "required" |
// {"type":"function","function":{"name":…}}.
func convertToolChoice(raw jsontext.Value) (*provider.ToolChoice, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var word string
	if json.Unmarshal(raw, &word) == nil {
		switch word {
		case "auto", "none", "required":
			return &provider.ToolChoice{Type: provider.ToolChoiceType(word)}, nil
		}
		return nil, invalid("tool_choice %q", word)
	}
	var named struct {
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if err := json.Unmarshal(raw, &named); err != nil || named.Function.Name == "" {
		return nil, invalid("tool_choice must be a word or name a function")
	}
	return &provider.ToolChoice{Type: provider.ToolChoiceTool, ToolName: named.Function.Name}, nil
}

func (f *Format) convert() (*provider.ResponseFormat, error) {
	if f == nil || f.Type == "text" {
		return nil, nil
	}
	switch f.Type {
	case "json_object":
		return &provider.ResponseFormat{Type: "json"}, nil
	case "json_schema":
		if f.JSONSchema == nil {
			return nil, invalid("response_format json_schema needs json_schema")
		}
		schema, err := wire.DecodeSchema(f.JSONSchema.Schema)
		if err != nil {
			return nil, invalid("response_format schema: %v", err)
		}
		return &provider.ResponseFormat{Type: "json", Schema: schema, Name: f.JSONSchema.Name,
			Description: f.JSONSchema.Description}, nil
	}
	return nil, invalid("response_format type %q", f.Type)
}

// efforts maps OpenAI's reasoning_effort names to pigo's.
var efforts = map[string]provider.ReasoningEffort{
	"":        provider.ReasoningDefault,
	"none":    provider.ReasoningNone,
	"minimal": provider.ReasoningMinimal,
	"low":     provider.ReasoningLow,
	"medium":  provider.ReasoningMedium,
	"high":    provider.ReasoningHigh,
	"xhigh":   provider.ReasoningXHigh,
}

func convertEffort(s string) (provider.ReasoningEffort, error) {
	e, ok := efforts[s]
	if !ok {
		return "", invalid("reasoning_effort %q", s)
	}
	return e, nil
}

// stringOrList reads a field that is one string or a list of them.
func stringOrList(raw jsontext.Value) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{one}, nil
	}
	var many []string
	err := json.Unmarshal(raw, &many)
	return many, err
}
