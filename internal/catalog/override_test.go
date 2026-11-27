package catalog

import (
	"slices"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func TestOverrides(t *testing.T) {
	raw := Raw{
		"openrouter": {Models: map[string]RawModel{
			"google/gemini-a": chat("A", "google/gemini-a"),
			"google/gemini-b": chat("B", "google/gemini-b"),
			"acme/old-name":   chat("Old", "acme/old-name"),
			"acme/secret":     chat("S", "acme/secret"),
		}},
		"prox": {Models: map[string]RawModel{"google/gemini-a": chat("A", "google/gemini-a")}},
	}
	ov := Overrides{
		"vendor:google":                   {Caps: &CapsPatch{Tools: ptr(true)}, DisplayName: "Gemini"},
		"model:google/gemini-a":           {DisplayName: "Gemini A"},
		"endpoint:google/gemini-a@prox":   {Price: &PricePatch{Input: ptr(MicroUSD(0)), Output: ptr(MicroUSD(0))}, Caps: &CapsPatch{Tools: ptr(false)}},
		"model:acme/old-name":             {PublicModel: "acme/new-name"},
		"endpoint:acme/secret@openrouter": {Hidden: true},
	}
	cat := Build(raw, listed("openrouter", "prox"), ov)

	a := cat.Endpoints("google/gemini-a")
	if len(a) != 2 || a[0].Name != "Gemini A" || !a[0].Caps.Tools || a[0].Price.Input == 0 {
		t.Errorf("model beats vendor; openrouter keeps its price: %+v", a[0])
	}
	if a[1].Price.Input != 0 || a[1].Price.Output != 0 || a[1].Caps.Tools {
		t.Errorf("the endpoint row wins on prox: %+v", a[1])
	}
	if b := cat.Endpoints("google/gemini-b"); b[0].Name != "Gemini" || !b[0].Caps.Tools {
		t.Errorf("vendor row alone: %+v", b[0])
	}
	if cat.Endpoints("acme/old-name") != nil || len(cat.Endpoints("acme/new-name")) != 1 {
		t.Error("publicModel moves the endpoint to the new id")
	}
	if m, ok := cat.Resolve("acme/old-name"); !ok || m != "acme/new-name" {
		t.Errorf("the old id still resolves, to the new one: %q %v", m, ok)
	}
	if cat.Endpoints("acme/secret") != nil {
		t.Error("a hidden endpoint is served")
	}
	if !slices.ContainsFunc(cat.Unmapped(), func(u Unmapped) bool { return u.UpstreamModel == "acme/secret" && u.Reason == "hidden by an override" }) {
		t.Errorf("a hidden endpoint is listed with its reason: %+v", cat.Unmapped())
	}
}

func TestOverrideKeys(t *testing.T) {
	for _, bad := range []string{"google", "model:", "endpoint:google/gemini-a", "upstream:x"} {
		if CheckKey(bad) == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
	if err := (Overrides{"vendor:x": {}, "model:a/b": {}, "endpoint:a/b@c": {}}).Check(); err != nil {
		t.Error(err)
	}
}
