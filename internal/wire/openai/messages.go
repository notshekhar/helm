package openai

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/url"
	"strings"

	"github.com/notshekhar/helm/internal/ai/provider"
)

// Message is one chat message. Content is a string, a list of parts, or
// null (an assistant turn that only calls tools).
type Message struct {
	Role             string         `json:"role"`
	Content          jsontext.Value `json:"content,omitempty"`
	ReasoningContent string         `json:"reasoning_content,omitempty"`
	ToolCalls        []ToolCall     `json:"tool_calls,omitempty"`
	ToolCallID       string         `json:"tool_call_id,omitempty"`
}

// ToolCall is an assistant's call, as it comes back in a later request.
type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// contentPart is every kind of content part in one struct.
type contentPart struct {
	Type       string         `json:"type"`
	Text       string         `json:"text,omitempty"`
	ImageURL   jsontext.Value `json:"image_url,omitempty"` // {"url":…} or, from some clients, a bare string
	InputAudio *struct {
		Data   string `json:"data"`
		Format string `json:"format"`
	} `json:"input_audio,omitempty"`
	File *struct {
		FileData string `json:"file_data"`
		Filename string `json:"filename,omitempty"`
	} `json:"file,omitempty"`
}

func convertMessages(msgs []Message) (provider.Prompt, error) {
	toolNames := map[string]string{} // tool_call_id → name, for tool results
	prompt := make(provider.Prompt, 0, len(msgs))
	for i, m := range msgs {
		pm, err := convertMessage(m, toolNames)
		if err != nil {
			return nil, invalid("messages[%d]: %v", i, err)
		}
		prompt = append(prompt, pm)
	}
	return prompt, nil
}

func convertMessage(m Message, toolNames map[string]string) (provider.Message, error) {
	parts, err := decodeContent(m.Content)
	if err != nil {
		return nil, err
	}
	switch m.Role {
	case "system", "developer":
		return provider.SystemMessage{Content: joinText(parts)}, nil
	case "user":
		return userMessage(parts)
	case "assistant":
		return assistantMessage(m, parts, toolNames)
	case "tool":
		output := provider.ToolOutputText{Value: joinText(parts)}
		return provider.ToolMessage{Content: []provider.ToolPart{provider.ToolResultPart{
			ToolCallID: m.ToolCallID, ToolName: toolNames[m.ToolCallID], Output: output}}}, nil
	}
	return nil, invalid("unknown role %q", m.Role)
}

// decodeContent reads string-or-parts content as parts; a string is one
// text part, null none.
func decodeContent(raw jsontext.Value) ([]contentPart, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return []contentPart{{Type: "text", Text: text}}, nil
	}
	var parts []contentPart
	if err := json.Unmarshal(raw, &parts); err != nil {
		return nil, invalid("content must be a string or a list of parts")
	}
	return parts, nil
}

func joinText(parts []contentPart) string {
	var texts []string
	for _, p := range parts {
		if p.Type == "text" {
			texts = append(texts, p.Text)
		}
	}
	return strings.Join(texts, "\n")
}

func userMessage(parts []contentPart) (provider.Message, error) {
	out := make([]provider.UserPart, 0, len(parts))
	for i, p := range parts {
		part, err := userPart(p)
		if err != nil {
			return nil, invalid("content[%d]: %v", i, err)
		}
		out = append(out, part)
	}
	return provider.UserMessage{Content: out}, nil
}

func userPart(p contentPart) (provider.UserPart, error) {
	switch p.Type {
	case "text":
		return provider.TextPart{Text: p.Text}, nil
	case "image_url":
		return imagePart(p.ImageURL)
	case "input_audio":
		if p.InputAudio == nil || p.InputAudio.Data == "" {
			return nil, invalid("input_audio needs data")
		}
		return provider.FilePart{Data: provider.FileDataBytes{Base64: p.InputAudio.Data},
			MediaType: audioMediaType(p.InputAudio.Format)}, nil
	case "file":
		if p.File == nil || p.File.FileData == "" {
			return nil, invalid("file needs file_data (file ids aren't supported)")
		}
		mediaType, data := splitDataURL(p.File.FileData, "application/octet-stream")
		return provider.FilePart{Data: provider.FileDataBytes{Base64: data}, MediaType: mediaType,
			Filename: p.File.Filename}, nil
	}
	return nil, invalid("unknown content part %q", p.Type)
}

func imagePart(raw jsontext.Value) (provider.UserPart, error) {
	var ref struct {
		URL string `json:"url"`
	}
	if json.Unmarshal(raw, &ref.URL) != nil {
		json.Unmarshal(raw, &ref)
	}
	if strings.HasPrefix(ref.URL, "data:") {
		mediaType, data := splitDataURL(ref.URL, "image/*")
		return provider.FilePart{Data: provider.FileDataBytes{Base64: data}, MediaType: mediaType}, nil
	}
	u, err := url.Parse(ref.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, invalid("image_url must be an http(s) or data: URL")
	}
	// "image/*", as the AI SDK says for an image whose type isn't known yet.
	return provider.FilePart{Data: provider.FileDataURL{URL: u}, MediaType: "image/*"}, nil
}

// splitDataURL reads "data:<type>;base64,<data>". Anything else is taken
// as bare base64 of type fallback.
func splitDataURL(s, fallback string) (mediaType, base64 string) {
	head, data, ok := strings.Cut(strings.TrimPrefix(s, "data:"), ",")
	if !ok || !strings.HasPrefix(s, "data:") {
		return fallback, s
	}
	mediaType, _, _ = strings.Cut(head, ";")
	if mediaType == "" {
		mediaType = fallback
	}
	return mediaType, data
}

func audioMediaType(format string) string {
	if format == "mp3" {
		return "audio/mpeg"
	}
	return "audio/" + format
}

func assistantMessage(m Message, parts []contentPart, toolNames map[string]string) (provider.Message, error) {
	var out []provider.AssistantPart
	if m.ReasoningContent != "" {
		out = append(out, provider.ReasoningPart{Text: m.ReasoningContent})
	}
	if text := joinText(parts); text != "" {
		out = append(out, provider.TextPart{Text: text})
	}
	for _, call := range m.ToolCalls {
		var input any = map[string]any{}
		if strings.TrimSpace(call.Function.Arguments) != "" {
			if err := json.Unmarshal([]byte(call.Function.Arguments), &input); err != nil {
				return nil, invalid("tool call %s: arguments aren't JSON", call.ID)
			}
		}
		toolNames[call.ID] = call.Function.Name
		out = append(out, provider.ToolCallPart{ToolCallID: call.ID, ToolName: call.Function.Name, Input: input})
	}
	return provider.AssistantMessage{Content: out}, nil
}
