package wire

import (
	"encoding/json/v2"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/notshekhar/helm/internal/ai/provider"
)

func decodeFixture(t *testing.T, name string) provider.CallOptions {
	t.Helper()
	f, err := os.Open("../../testdata/wire/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	req, err := Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	opts, err := req.CallOptions()
	if err != nil {
		t.Fatal(err)
	}
	return opts
}

func TestChatFixture(t *testing.T) {
	opts := decodeFixture(t, "request-chat.json")

	if len(opts.Prompt) != 4 {
		t.Fatalf("want 4 messages, got %d", len(opts.Prompt))
	}
	if sys := opts.Prompt[0].(provider.SystemMessage); sys.Content != "You are oboe." {
		t.Errorf("system: %+v", sys)
	}
	user := opts.Prompt[1].(provider.UserMessage)
	if img := user.Content[1].(provider.FilePart); img.Data.(provider.FileDataBytes).Base64 != "iVBORw0KGgo=" {
		t.Errorf("inline file: %+v", img)
	}
	if pdf := user.Content[2].(provider.FilePart); pdf.Data.(provider.FileDataURL).URL.Host != "example.com" {
		t.Errorf("url file: %+v", pdf)
	}
	asst := opts.Prompt[2].(provider.AssistantMessage)
	if r := asst.Content[0].(provider.ReasoningPart); r.ProviderOptions["anthropic"]["signature"] != "sig" {
		t.Errorf("reasoning signature lost: %+v", r)
	}
	if call := asst.Content[1].(provider.ToolCallPart); call.Input.(map[string]any)["q"] != "cats" {
		t.Errorf("tool-call input: %+v", call)
	}
	result := opts.Prompt[3].(provider.ToolMessage).Content[0].(provider.ToolResultPart)
	if _, ok := result.Output.(provider.ToolOutputJSON); !ok {
		t.Errorf("tool result output: %T", result.Output)
	}

	if *opts.MaxOutputTokens != 8192 || opts.Temperature == nil || *opts.Temperature != 0 {
		t.Errorf("a temperature of 0 must survive as a set 0: %v", opts.Temperature)
	}
	if opts.Reasoning != provider.ReasoningMedium || opts.ToolChoice.Type != provider.ToolChoiceAuto {
		t.Errorf("reasoning %q, tool choice %+v", opts.Reasoning, opts.ToolChoice)
	}
	if opts.ProviderOptions["openrouter"]["usage"] == nil {
		t.Error("provider options lost")
	}
}

// zod writes a nullable field as a type list; pigo's schema holds one type,
// so it must arrive as the equivalent anyOf rather than fail or be dropped.
func TestTypeListBecomesAnyOf(t *testing.T) {
	tool := decodeFixture(t, "request-chat.json").Tools[0].(provider.FunctionTool)
	q, _ := tool.InputSchema.Properties.Get("q")
	got, _ := json.Marshal(q)
	if string(got) != `{"anyOf":[{"type":"string"},{"type":"null"}]}` {
		t.Errorf("got %s", got)
	}
}

func TestTypeListKeepsAnExistingAnyOf(t *testing.T) {
	s, err := DecodeSchema([]byte(`{"type":["string","null"],"anyOf":[{"minLength":1},{"const":"x"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(s)
	want := `{"anyOf":[{"minLength":1},{"const":"x"}],"allOf":[{"anyOf":[{"type":"string"},{"type":"null"}]}]}`
	if string(got) != want {
		t.Errorf("both conditions must hold:\n got %s\nwant %s", got, want)
	}
}

func TestDecodeRejects(t *testing.T) {
	cases := map[string]string{
		"wrong version":       `{"v":2,"model":"m","prompt":[{"role":"system","content":"x"}]}`,
		"no model":            `{"v":1,"prompt":[{"role":"system","content":"x"}]}`,
		"empty prompt":        `{"v":1,"model":"m","prompt":[]}`,
		"misspelt field":      `{"v":1,"model":"m","temprature":1,"prompt":[{"role":"system","content":"x"}]}`,
		"not json":            `{"v":1,`,
		"unknown role":        `{"v":1,"model":"m","prompt":[{"role":"robot","content":[]}]}`,
		"part in wrong role":  `{"v":1,"model":"m","prompt":[{"role":"user","content":[{"type":"tool-call","toolCallId":"c","toolName":"t","input":{}}]}]}`,
		"two kinds of data":   `{"v":1,"model":"m","prompt":[{"role":"user","content":[{"type":"file","mediaType":"image/png","data":{"base64":"x","url":"https://a"}}]}]}`,
		"misspelt part field": `{"v":1,"model":"m","prompt":[{"role":"user","content":[{"type":"text","txt":"hi"}]}]}`,
		"bad effort":          `{"v":1,"model":"m","reasoning":{"effort":"max"},"prompt":[{"role":"system","content":"x"}]}`,
		"tool with no schema": `{"v":1,"model":"m","tools":[{"type":"function","name":"t"}],"prompt":[{"role":"system","content":"x"}]}`,
		"bad tool output":     `{"v":1,"model":"m","prompt":[{"role":"tool","content":[{"type":"tool-result","toolCallId":"c","toolName":"t","output":{"type":"text","value":3}}]}]}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			req, err := Decode(strings.NewReader(body))
			if err == nil {
				_, err = req.CallOptions()
			}
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("want ErrInvalid, got %v", err)
			}
		})
	}
}
