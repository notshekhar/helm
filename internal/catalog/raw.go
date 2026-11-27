package catalog

import (
	"compress/gzip"
	"encoding/json/v2"
	"fmt"
	"io"
)

// Raw is models.dev's api.json, keyed by provider ("openrouter", "groq",
// "anthropic", …). Only the fields helm uses are kept, so writing a Raw
// back out also trims it — that's how the embedded snapshot stays small.
type Raw map[string]RawProvider

type RawProvider struct {
	Name   string              `json:"name"`
	Models map[string]RawModel `json:"models"`
}

type RawModel struct {
	Name             string               `json:"name"`
	Type             string               `json:"type,omitempty"` // empty or "chat" = a language model
	Status           string               `json:"status,omitempty"`
	Canonical        string               `json:"canonical_model_id,omitempty"`
	ReleaseDate      string               `json:"release_date,omitempty"`
	ToolCall         *bool                `json:"tool_call,omitempty"`
	StructuredOutput bool                 `json:"structured_output,omitempty"`
	Reasoning        bool                 `json:"reasoning,omitempty"`
	ReasoningOptions []RawReasoningOption `json:"reasoning_options,omitempty"`
	Modalities       RawModalities        `json:"modalities"`
	Limit            RawLimit             `json:"limit"`
	Cost             *RawCost             `json:"cost,omitempty"`
}

type RawReasoningOption struct {
	Type   string   `json:"type"`             // "effort" | "toggle" | "budget_tokens"
	Values []string `json:"values,omitempty"` // for "effort"
	Min    *int     `json:"min,omitempty"`    // for "budget_tokens"
}

type RawModalities struct {
	Input  []string `json:"input"`
	Output []string `json:"output"`
}

type RawLimit struct {
	Context int `json:"context"`
	Output  int `json:"output"`
}

// RawCost is USD per million tokens.
type RawCost struct {
	Input       float64   `json:"input"`
	Output      float64   `json:"output"`
	CacheRead   *float64  `json:"cache_read,omitempty"`
	CacheWrite  *float64  `json:"cache_write,omitempty"`
	Reasoning   *float64  `json:"reasoning,omitempty"`
	InputAudio  *float64  `json:"input_audio,omitempty"`
	OutputAudio *float64  `json:"output_audio,omitempty"`
	Tiers       []RawTier `json:"tiers,omitempty"`
}

type RawTier struct {
	Input      *float64 `json:"input,omitempty"`
	Output     *float64 `json:"output,omitempty"`
	CacheRead  *float64 `json:"cache_read,omitempty"`
	CacheWrite *float64 `json:"cache_write,omitempty"`
	Tier       struct {
		Type string `json:"type"`
		Size int    `json:"size"`
	} `json:"tier"`
}

// ModelCount is the number of model listings across every provider.
func (r Raw) ModelCount() int {
	n := 0
	for _, p := range r {
		n += len(p.Models)
	}
	return n
}

// ParseRaw decodes api.json (plain JSON).
func ParseRaw(rd io.Reader) (Raw, error) {
	var raw Raw
	if err := json.UnmarshalRead(rd, &raw); err != nil {
		return nil, fmt.Errorf("models.dev: %w", err)
	}
	return raw, nil
}

// ReadSnapshot decodes a gzipped, trimmed snapshot written by WriteSnapshot.
func ReadSnapshot(rd io.Reader) (Raw, error) {
	zr, err := gzip.NewReader(rd)
	if err != nil {
		return nil, fmt.Errorf("catalog snapshot: %w", err)
	}
	defer zr.Close()
	return ParseRaw(zr)
}

// WriteSnapshot writes raw trimmed to helm's fields and gzipped.
func WriteSnapshot(w io.Writer, raw Raw) error {
	zw := gzip.NewWriter(w)
	if err := json.MarshalWrite(zw, raw, json.Deterministic(true)); err != nil {
		return err
	}
	return zw.Close()
}
