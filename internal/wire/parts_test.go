package wire

import (
	"encoding/json/v2"
	"errors"
	"testing"

	"github.com/notshekhar/helm/internal/ai/provider"
)

func ptr(n int64) *int64 { return &n }

func TestEncodePart(t *testing.T) {
	cases := map[string]struct {
		part provider.StreamPart
		want string
	}{
		"text delta": {provider.TextDelta{ID: "t1", Delta: "Hello"}, `{"type":"text-delta","id":"t1","delta":"Hello"}`},
		"tool input start": {provider.ToolInputStart{ID: "c1", ToolName: "search"},
			`{"type":"tool-input-start","id":"c1","toolName":"search"}`},
		"tool call keeps the raw input string": {provider.ToolCall{ToolCallID: "c1", ToolName: "search", Input: `{"q":"…"}`},
			`{"type":"tool-call","toolCallId":"c1","toolName":"search","input":"{\"q\":\"…\"}"}`},
		"finish": {provider.Finish{
			FinishReason: provider.FinishReason{Unified: provider.FinishStop, Raw: "end_turn"},
			Usage:        provider.Usage{InputTokens: provider.InputTokens{Total: ptr(12)}, OutputTokens: provider.OutputTokens{Total: ptr(3)}},
		}, `{"type":"finish","finishReason":{"unified":"stop","raw":"end_turn"},"usage":{"inputTokens":{"total":12},"outputTokens":{"total":3}}}`},
		"file bytes go out as base64": {provider.File{MediaType: "image/png", Data: provider.FileDataBytes{Data: []byte("png")}},
			`{"type":"file","mediaType":"image/png","data":{"base64":"cG5n"}}`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			out, ok := EncodePart(tc.part)
			if !ok {
				t.Fatal("part was dropped")
			}
			got, _ := json.Marshal(out)
			if string(got) != tc.want {
				t.Errorf("\n got %s\nwant %s", got, tc.want)
			}
		})
	}
}

func TestEncodePartDropsErrorsAndRaw(t *testing.T) {
	for _, p := range []provider.StreamPart{provider.ErrorPart{Err: errors.New("x")}, provider.Raw{}} {
		if _, ok := EncodePart(p); ok {
			t.Errorf("%T must not be encoded as-is", p)
		}
	}
}
