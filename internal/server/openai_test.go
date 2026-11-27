package server

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/notshekhar/helm/internal/wire/openai"
)

const hiCompletion = `{"model":"vendor/m","messages":[{"role":"user","content":"hi"}]`

// dataLines reads an OpenAI stream: each `data:` payload, in order.
func dataLines(body string) []string {
	var out []string
	for _, line := range strings.Split(body, "\n") {
		if data, ok := strings.CutPrefix(line, "data: "); ok {
			out = append(out, data)
		}
	}
	return out
}

func TestChatCompletionsStream(t *testing.T) {
	h, secret := newModelServer(t, startFake(t, &fakeUpstream{reply: textReply}))
	rec := post(h, secret, "/v1/chat/completions", hiCompletion+`,"stream":true}`)
	if rec.Code != 200 || rec.Header().Get("x-helm-endpoint") != "vendor/m@gw" {
		t.Fatalf("%d %v: %s", rec.Code, rec.Header(), rec.Body)
	}
	lines := dataLines(rec.Body.String())
	if lines[len(lines)-1] != "[DONE]" {
		t.Fatalf("no [DONE]: %v", lines)
	}
	var chunks []openai.Completion
	for _, l := range lines[:len(lines)-1] {
		var c openai.Completion
		if err := json.Unmarshal([]byte(l), &c); err != nil {
			t.Fatalf("%s: %v", l, err)
		}
		chunks = append(chunks, c)
	}
	var text strings.Builder
	for _, c := range chunks {
		if d := c.Choices[0].Delta; d.Content != nil {
			text.WriteString(*d.Content)
		}
		if c.Object != "chat.completion.chunk" || c.Model != "vendor/m" || c.ID != chunks[0].ID {
			t.Errorf("chunk header: %+v", c)
		}
	}
	if chunks[0].Choices[0].Delta.Role != "assistant" || text.String() != "Hello" {
		t.Errorf("first %+v, text %q", chunks[0].Choices[0].Delta, text.String())
	}
	last := chunks[len(chunks)-1]
	u := last.Usage
	if *last.Choices[0].FinishReason != "stop" || u.PromptTokens != 1000 || u.CompletionTokens != 500 ||
		u.PromptTokensDetails.CachedTokens != 800 || u.Cost <= 0 || u.Helm.Endpoint != "vendor/m@gw" {
		t.Errorf("last chunk: %+v usage %+v", last.Choices[0], u)
	}
	for _, c := range chunks[:len(chunks)-1] {
		if c.Usage != nil || c.Choices[0].FinishReason != nil {
			t.Errorf("only the last chunk ends: %+v", c)
		}
	}
}

func TestChatCompletionsToolCall(t *testing.T) {
	reply := `{"id":"r1","object":"chat.completion","created":1,"model":"vendor/m","choices":[{"index":0,
		"message":{"role":"assistant","reasoning":"need to search","tool_calls":[{"id":"c1","type":"function","function":{"name":"search","arguments":"{\"q\":\"cats\"}"}}]},
		"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":10,"completion_tokens":2}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, reply)
	}))
	defer srv.Close()
	h, secret := newModelServer(t, srv.URL)
	rec := post(h, secret, "/v1/chat/completions", hiCompletion+`,
		"tools":[{"type":"function","function":{"name":"search","parameters":{"type":"object","properties":{"q":{"type":"string"}}}}}]}`)
	var got openai.Completion
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 {
		t.Fatalf("%d %v: %s", rec.Code, err, rec.Body)
	}
	msg := got.Choices[0].Message
	if got.Object != "chat.completion" || *got.Choices[0].FinishReason != "tool_calls" || msg.ReasoningContent != "need to search" ||
		len(msg.ToolCalls) != 1 || msg.ToolCalls[0].Function.Name != "search" || msg.ToolCalls[0].Function.Arguments != `{"q":"cats"}` {
		t.Errorf("completion: %s", rec.Body)
	}
	if got.Usage.PromptTokens != 10 || got.Usage.Cost != float64(10*3+2*15)/1_000_000 {
		t.Errorf("usage: %+v", got.Usage)
	}
}

// A streamed tool call arrives in pieces under one index.
func TestChatCompletionsStreamedToolCall(t *testing.T) {
	h, secret := newModelServer(t, startFake(t, &fakeUpstream{reply: toolReply}))
	rec := post(h, secret, "/v1/chat/completions", hiCompletion+`,"stream":true,
		"tools":[{"type":"function","function":{"name":"search"}}]}`)
	var args strings.Builder
	var reasons []string
	for _, l := range dataLines(rec.Body.String()) {
		var c openai.Completion
		if json.Unmarshal([]byte(l), &c) != nil || len(c.Choices) == 0 {
			continue
		}
		for _, tc := range c.Choices[0].Delta.ToolCalls {
			if tc.Index != 0 {
				t.Errorf("index %d", tc.Index)
			}
			args.WriteString(tc.Function.Arguments)
		}
		if r := c.Choices[0].FinishReason; r != nil {
			reasons = append(reasons, *r)
		}
	}
	if args.String() != `{"q":"cats"}` || len(reasons) != 1 || reasons[0] != "tool_calls" {
		t.Errorf("arguments %q, finish %v: %s", args.String(), reasons, rec.Body)
	}
}

func TestChatCompletionsRefusalBeforeCommit(t *testing.T) {
	h, secret := newModelServer(t, startFake(t, &fakeUpstream{status: 400}))
	rec := post(h, secret, "/v1/chat/completions", hiCompletion+`,"stream":true}`)
	var body errorBody
	json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != 400 || body.Error.Class != "invalid_request" || len(body.Error.Attempts) != 1 {
		t.Fatalf("got %d: %s", rec.Code, rec.Body)
	}
}
