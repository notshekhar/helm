package catalog

import "testing"

// Real listings from models.dev (2026-11-24), one per rule.
func TestPublicID(t *testing.T) {
	cases := []struct {
		name, upstreamModel, canonical string
		want                           ModelID
	}{
		{"aggregator id, dots become dashes", "anthropic/claude-sonnet-5.5", "anthropic/claude-sonnet-5-5", "anthropic/claude-sonnet-5-5"},
		{"bare host id trusts the canonical", "llama-3.3-70b-versatile", "meta/llama-3.3-70b-instruct", "meta/llama-3-3-70b-instruct"},
		{"vendor alias takes the canonical vendor", "meta-llama/llama-3.3-70b-instruct", "meta/llama-3.3-70b-instruct", "meta/llama-3-3-70b-instruct"},
		{"a variant keeps its own name", "anthropic/claude-opus-4.8-fast", "anthropic/claude-opus-4-8", "anthropic/claude-opus-4-8-fast"},
		{"a dated snapshot is its own model", "openai/gpt-4o-mini-2024-07-18", "openai/gpt-4o-mini", "openai/gpt-4o-mini-2024-07-18"},
		{"variant under a renamed vendor", "zai/glm-5.3-fast", "zhipuai/glm-5.3", "zhipuai/glm-5-3-fast"},
		{"undated alias of a dated canonical", "anthropic/claude-sonnet-4.5", "anthropic/claude-sonnet-4-5-20250929", "anthropic/claude-sonnet-4-5"},
		{"abbreviation of the canonical", "nvidia/nemotron-3.5-super-vl", "nvidia/nemotron-3.5-super-vl-120b-a12b", "nvidia/nemotron-3-5-super-vl-120b-a12b"},
		{"openrouter free tier", "nvidia/nemotron-3.5-super-vl:free", "nvidia/nemotron-3.5-super-vl-120b-a12b", "nvidia/nemotron-3-5-super-vl-120b-a12b:free"},
		{"vercel free tier", "nvidia/nemotron-3.5-lightning-free", "nvidia/nemotron-3.5-lightning", "nvidia/nemotron-3-5-lightning:free"},
		{"no canonical, prefixed", "microsoft/phi-4", "", "microsoft/phi-4"},
		{"single-vendor host", "mercury-2", "inception/mercury-2", "inception/mercury-2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := publicID(tc.upstreamModel, tc.canonical)
			if !ok || got != tc.want {
				t.Fatalf("publicID(%q, %q) = %q, %v; want %q", tc.upstreamModel, tc.canonical, got, ok, tc.want)
			}
		})
	}
}

func TestPublicIDNeedsAVendor(t *testing.T) {
	if id, ok := publicID("some-model", ""); ok {
		t.Fatalf("a bare id with no canonical can't be placed, got %q", id)
	}
}

func TestNormalizeOnlyTouchesVersionDots(t *testing.T) {
	for in, want := range map[string]string{
		"Claude-Sonnet-4.5": "claude-sonnet-4-5",
		"gpt-5.6-luna":      "gpt-5-6-luna",
		"v.2":               "v.2", // a dot not between digits stays
		"4.":                "4.",
	} {
		if got := normalize(in); got != want {
			t.Errorf("normalize(%q) = %q, want %q", in, got, want)
		}
	}
}
