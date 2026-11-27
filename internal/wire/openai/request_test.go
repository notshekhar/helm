package openai

import (
	"errors"
	"strings"
	"testing"

	"github.com/notshekhar/helm/internal/ai/provider"
	"github.com/notshekhar/helm/internal/wire"
)

func decode(t *testing.T, body string) Request {
	t.Helper()
	req, err := Decode(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func options(t *testing.T, body string) provider.CallOptions {
	t.Helper()
	opts, err := decode(t, body).CallOptions()
	if err != nil {
		t.Fatal(err)
	}
	return opts
}

func TestMessagesBecomeAPrompt(t *testing.T) {
	opts := options(t, `{"model":"m","user":"ignored","parallel_tool_calls":true,"messages":[
		{"role":"developer","content":"be brief"},
		{"role":"user","content":[
			{"type":"text","text":"look"},
			{"type":"image_url","image_url":{"url":"data:image/png;base64,iVBO"}},
			{"type":"image_url","image_url":{"url":"https://x.test/cat.jpg","detail":"low"}},
			{"type":"input_audio","input_audio":{"data":"AAAA","format":"mp3"}},
			{"type":"file","file":{"file_data":"data:application/pdf;base64,JVBE","filename":"a.pdf"}}]},
		{"role":"assistant","content":null,"reasoning_content":"hmm","tool_calls":[
			{"id":"c1","type":"function","function":{"name":"search","arguments":"{\"q\":\"cats\"}"}}]},
		{"role":"tool","tool_call_id":"c1","content":"[]"}]}`)

	if s := opts.Prompt[0].(provider.SystemMessage); s.Content != "be brief" {
		t.Errorf("system: %+v", s)
	}
	user := opts.Prompt[1].(provider.UserMessage).Content
	if len(user) != 5 {
		t.Fatalf("user parts: %+v", user)
	}
	want := []struct{ mediaType, data string }{{"image/png", "iVBO"}, {"image/*", "https://x.test/cat.jpg"}, {"audio/mpeg", "AAAA"}, {"application/pdf", "JVBE"}}
	for i, w := range want {
		f := user[i+1].(provider.FilePart)
		got := ""
		switch d := f.Data.(type) {
		case provider.FileDataBytes:
			got = d.Base64
		case provider.FileDataURL:
			got = d.URL.String()
		}
		if f.MediaType != w.mediaType || got != w.data {
			t.Errorf("part %d: %s %s", i+1, f.MediaType, got)
		}
	}
	asst := opts.Prompt[2].(provider.AssistantMessage).Content
	call := asst[1].(provider.ToolCallPart)
	if asst[0].(provider.ReasoningPart).Text != "hmm" || call.ToolName != "search" || call.Input.(map[string]any)["q"] != "cats" {
		t.Errorf("assistant: %+v", asst)
	}
	// The tool result learns its tool's name from the call before it.
	result := opts.Prompt[3].(provider.ToolMessage).Content[0].(provider.ToolResultPart)
	if result.ToolName != "search" || result.Output.(provider.ToolOutputText).Value != "[]" {
		t.Errorf("tool result: %+v", result)
	}
}

func TestOptionsAndNarrowing(t *testing.T) {
	req := decode(t, `{"model":"m","messages":[{"role":"user","content":"hi"}],
		"max_tokens":10,"max_completion_tokens":20,"stop":"END","reasoning_effort":"none",
		"tool_choice":{"type":"function","function":{"name":"search"}},
		"tools":[{"type":"function","function":{"name":"search","parameters":{"type":"object","properties":{"q":{"type":["string","null"]}}}}}],
		"response_format":{"type":"json_schema","json_schema":{"name":"out","schema":{"type":"object"}}},
		"provider":{"only":["vercel"],"sort":"price","allow_fallbacks":false,"max_price":{"prompt":3}}}`)
	opts, err := req.CallOptions()
	if err != nil {
		t.Fatal(err)
	}
	if *opts.MaxOutputTokens != 20 || opts.StopSequences[0] != "END" || opts.Reasoning != provider.ReasoningNone {
		t.Errorf("knobs: %+v", opts)
	}
	if opts.ToolChoice.Type != provider.ToolChoiceTool || opts.ToolChoice.ToolName != "search" || len(opts.Tools) != 1 {
		t.Errorf("tools: %+v %+v", opts.ToolChoice, opts.Tools)
	}
	if opts.ResponseFormat.Type != "json" || opts.ResponseFormat.Name != "out" || opts.ResponseFormat.Schema == nil {
		t.Errorf("format: %+v", opts.ResponseFormat)
	}
	n := req.Narrowing()
	if n.Only[0] != "vercel" || n.Sort != "price" || *n.MaxPrice.InputPerMTok != 3 || n.MaxPrice.OutputPerMTok != nil {
		t.Errorf("narrowing: %+v", n)
	}
}

func TestRefusals(t *testing.T) {
	for name, body := range map[string]string{
		"n above 1":      `{"model":"m","n":2,"messages":[{"role":"user","content":"hi"}]}`,
		"no messages":    `{"model":"m","messages":[]}`,
		"bad effort":     `{"model":"m","reasoning_effort":"max","messages":[{"role":"user","content":"hi"}]}`,
		"file by id":     `{"model":"m","messages":[{"role":"user","content":[{"type":"file","file":{"file_id":"f1"}}]}]}`,
		"ftp image":      `{"model":"m","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"ftp://x"}}]}]}`,
		"bad arguments":  `{"model":"m","messages":[{"role":"assistant","tool_calls":[{"id":"c","function":{"name":"f","arguments":"{"}}]}]}`,
		"unknown choice": `{"model":"m","tool_choice":"any","messages":[{"role":"user","content":"hi"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			req, err := Decode(strings.NewReader(body))
			if err == nil {
				_, err = req.CallOptions()
			}
			if !errors.Is(err, wire.ErrInvalid) {
				t.Fatalf("got %v", err)
			}
		})
	}
}
