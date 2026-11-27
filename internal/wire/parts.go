package wire

import (
	"encoding/base64"
	"time"

	"github.com/notshekhar/helm/internal/ai/provider"
)

// OutPart is one piece of model output, as a stream event's data and as an
// item of /v1/generate's content. Type is the AI SDK's part name.
type OutPart struct {
	Type string `json:"type"`
	ID   string `json:"id,omitempty"`

	Delta string `json:"delta,omitempty"`
	Text  string `json:"text,omitempty"`

	ToolCallID       string `json:"toolCallId,omitempty"`
	ToolName         string `json:"toolName,omitempty"`
	Input            string `json:"input,omitempty"` // tool-call: raw JSON, exactly as the model wrote it
	Result           any    `json:"result,omitempty"`
	IsError          bool   `json:"isError,omitzero"`
	Preliminary      bool   `json:"preliminary,omitzero"`
	ProviderExecuted bool   `json:"providerExecuted,omitzero"`
	Dynamic          bool   `json:"dynamic,omitzero"`
	Title            string `json:"title,omitempty"`
	ApprovalID       string `json:"approvalId,omitempty"`
	Kind             string `json:"kind,omitempty"`

	SourceType string    `json:"sourceType,omitempty"`
	URL        string    `json:"url,omitempty"`
	MediaType  string    `json:"mediaType,omitempty"`
	Filename   string    `json:"filename,omitempty"`
	Data       *FileData `json:"data,omitempty"`

	ModelID   string     `json:"modelId,omitempty"`
	Timestamp *time.Time `json:"timestamp,omitempty"`

	Warnings     []provider.Warning `json:"warnings,omitempty"`
	FinishReason *FinishReason      `json:"finishReason,omitempty"`
	Usage        *Usage             `json:"usage,omitempty"`

	ProviderMetadata provider.ProviderMetadata `json:"providerMetadata,omitempty"`
}

// FinishReason is the AI SDK's {unified, raw} pair.
type FinishReason struct {
	Unified string `json:"unified"`
	Raw     string `json:"raw,omitempty"`
}

// Usage is the AI SDK's usage shape; a missing figure is omitted, not 0.
type Usage struct {
	InputTokens  InputTokens    `json:"inputTokens"`
	OutputTokens OutputTokens   `json:"outputTokens"`
	Raw          map[string]any `json:"raw,omitempty"`
}

// InputTokens breaks down prompt tokens.
type InputTokens struct {
	Total      *int64 `json:"total,omitempty"`
	NoCache    *int64 `json:"noCache,omitempty"`
	CacheRead  *int64 `json:"cacheRead,omitempty"`
	CacheWrite *int64 `json:"cacheWrite,omitempty"`
}

// OutputTokens breaks down completion tokens.
type OutputTokens struct {
	Total     *int64 `json:"total,omitempty"`
	Text      *int64 `json:"text,omitempty"`
	Reasoning *int64 `json:"reasoning,omitempty"`
}

// EncodePart converts a pigo part. ok is false for parts that never go on
// the wire as-is: errors (the server classifies them) and raw chunks.
func EncodePart(part provider.StreamPart) (out OutPart, ok bool) {
	out = OutPart{Type: part.StreamPartType()}
	switch p := part.(type) {
	case provider.ErrorPart, provider.Raw:
		return OutPart{}, false
	case provider.StreamStart:
		out.Warnings = p.Warnings
	case provider.TextStart:
		out.ID, out.ProviderMetadata = p.ID, p.ProviderMetadata
	case provider.TextDelta:
		out.ID, out.Delta, out.ProviderMetadata = p.ID, p.Delta, p.ProviderMetadata
	case provider.TextEnd:
		out.ID, out.ProviderMetadata = p.ID, p.ProviderMetadata
	case provider.ReasoningStart:
		out.ID, out.ProviderMetadata = p.ID, p.ProviderMetadata
	case provider.ReasoningDelta:
		out.ID, out.Delta, out.ProviderMetadata = p.ID, p.Delta, p.ProviderMetadata
	case provider.ReasoningEnd:
		out.ID, out.ProviderMetadata = p.ID, p.ProviderMetadata
	case provider.ToolInputStart:
		out.ID, out.ToolName, out.ProviderExecuted, out.Dynamic, out.Title = p.ID, p.ToolName, p.ProviderExecuted, p.Dynamic, p.Title
		out.ProviderMetadata = p.ProviderMetadata
	case provider.ToolInputDelta:
		out.ID, out.Delta, out.ProviderMetadata = p.ID, p.Delta, p.ProviderMetadata
	case provider.ToolInputEnd:
		out.ID, out.ProviderMetadata = p.ID, p.ProviderMetadata
	case provider.ResponseMetadataPart:
		out.ID, out.ModelID = p.ID, p.ModelID
		if !p.Timestamp.IsZero() {
			out.Timestamp = &p.Timestamp
		}
	case provider.Finish:
		reason, usage := EncodeFinishReason(p.FinishReason), EncodeUsage(p.Usage)
		out.FinishReason, out.Usage = &reason, &usage
		out.ProviderMetadata = p.ProviderMetadata
	default:
		content, isContent := part.(provider.Content)
		if !isContent {
			return OutPart{}, false
		}
		return EncodeContent(content), true
	}
	return out, true
}

// EncodeContent converts one finished piece of output.
func EncodeContent(c provider.Content) OutPart {
	out := OutPart{Type: c.StreamPartType()}
	switch p := c.(type) {
	case provider.Text:
		out.Text, out.ProviderMetadata = p.Text, p.ProviderMetadata
	case provider.Reasoning:
		out.Text, out.ProviderMetadata = p.Text, p.ProviderMetadata
	case provider.File:
		out.MediaType, out.Data, out.ProviderMetadata = p.MediaType, encodeFileData(p.Data), p.ProviderMetadata
	case provider.ReasoningFile:
		out.MediaType, out.Data, out.ProviderMetadata = p.MediaType, encodeFileData(p.Data), p.ProviderMetadata
	case provider.Source:
		out.SourceType, out.ID, out.URL, out.MediaType = string(p.SourceType), p.ID, p.URL, p.MediaType
		out.Filename, out.Title, out.ProviderMetadata = p.Filename, p.Title, p.ProviderMetadata
	case provider.ToolCall:
		out.ToolCallID, out.ToolName, out.Input = p.ToolCallID, p.ToolName, p.Input
		out.ProviderExecuted, out.Dynamic, out.ProviderMetadata = p.ProviderExecuted, p.Dynamic, p.ProviderMetadata
	case provider.ToolResult:
		out.ToolCallID, out.ToolName, out.Result = p.ToolCallID, p.ToolName, p.Result
		out.IsError, out.Preliminary, out.Dynamic, out.ProviderMetadata = p.IsError, p.Preliminary, p.Dynamic, p.ProviderMetadata
	case provider.ToolApprovalRequest:
		out.ApprovalID, out.ToolCallID, out.ProviderMetadata = p.ApprovalID, p.ToolCallID, p.ProviderMetadata
	case provider.CustomContent:
		out.Kind, out.ProviderMetadata = p.Kind, p.ProviderMetadata
	}
	return out
}

// EncodeFinishReason converts a finish reason.
func EncodeFinishReason(r provider.FinishReason) FinishReason {
	return FinishReason{Unified: string(r.Unified), Raw: r.Raw}
}

// EncodeUsage converts a usage report.
func EncodeUsage(u provider.Usage) Usage {
	return Usage{
		InputTokens:  InputTokens{Total: u.InputTokens.Total, NoCache: u.InputTokens.NoCache, CacheRead: u.InputTokens.CacheRead, CacheWrite: u.InputTokens.CacheWrite},
		OutputTokens: OutputTokens{Total: u.OutputTokens.Total, Text: u.OutputTokens.Text, Reasoning: u.OutputTokens.Reasoning},
		Raw:          u.Raw,
	}
}

func encodeFileData(d provider.FileData) *FileData {
	switch f := d.(type) {
	case provider.FileDataBytes:
		if f.Base64 != "" {
			return &FileData{Base64: f.Base64}
		}
		return &FileData{Base64: base64.StdEncoding.EncodeToString(f.Data)}
	case provider.FileDataURL:
		return &FileData{URL: f.URL.String()}
	case provider.FileDataText:
		return &FileData{Text: f.Text}
	}
	return nil
}
