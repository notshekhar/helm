package openai

import (
	"encoding/json/v2"
	"testing"

	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/wire"
)

func chunks(t *testing.T, c *Chunker, parts ...provider.StreamPart) []string {
	t.Helper()
	var out []string
	for _, p := range parts {
		if chunk, ok := c.Part(p); ok {
			b, _ := json.Marshal(chunk.Choices[0].Delta)
			out = append(out, string(b))
		}
	}
	return out
}

func TestToolCallsAreNumberedAndNeverSentTwice(t *testing.T) {
	c := NewChunker("id", 1, "m")
	got := chunks(t, c,
		provider.ToolInputStart{ID: "a", ToolName: "search"},
		provider.ToolInputDelta{ID: "a", Delta: `{"q":1}`},
		provider.ToolCall{ToolCallID: "a", ToolName: "search", Input: `{"q":1}`}, // already streamed
		provider.ToolCall{ToolCallID: "b", ToolName: "time", Input: `{}`},        // came whole
		provider.Finish{FinishReason: provider.FinishReason{Unified: provider.FinishToolCalls}},
	)
	want := []string{
		`{"tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"search","arguments":""}}]}`,
		`{"tool_calls":[{"index":0,"function":{"arguments":"{\"q\":1}"}}]}`,
		`{"tool_calls":[{"index":1,"id":"b","type":"function","function":{"name":"time","arguments":"{}"}}]}`,
	}
	if len(got) != len(want) {
		t.Fatalf("chunks:\n%v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("chunk %d:\n got %s\nwant %s", i, got[i], want[i])
		}
	}
	end := c.End(wire.Summary{Status: "ok", UpstreamCostMicroUSD: 1500})
	if *end.Choices[0].FinishReason != "tool_calls" || end.Usage.Cost != 0.0015 {
		t.Errorf("end: %+v %+v", end.Choices[0], end.Usage)
	}
}

func TestAFailedStreamEndsInError(t *testing.T) {
	c := NewChunker("id", 1, "m")
	c.Part(provider.Finish{FinishReason: provider.FinishReason{Unified: provider.FinishStop}})
	if got := *c.End(wire.Summary{Status: "error"}).Choices[0].FinishReason; got != "error" {
		t.Errorf("finish: %s", got)
	}
}
