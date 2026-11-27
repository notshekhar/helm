package match

import (
	"testing"

	"github.com/notshekhar/helm/internal/catalog"
)

func TestGlob(t *testing.T) {
	for _, tc := range []struct {
		pattern, s string
		want       bool
	}{
		{"*", "anthropic/claude-sonnet-4-5", true},
		{"anthropic/*", "anthropic/claude-sonnet-4-5", true},
		{"anthropic/*", "google/gemini-3-pro", false},
		{"*:free", "meta/llama-3-3-70b:free", true},
		{"*:free", "meta/llama-3-3-70b", false},
		{"oboe:*", "oboe:user:42", true},
		{"oboe:*", "internal:me", false},
		{"a*b*c", "a-x-b-y-c", true},
		{"a*b*c", "a-x-c", false},
		{"exact", "exact", true},
		{"exact", "exactly", false},
	} {
		if got := Glob(tc.pattern, tc.s); got != tc.want {
			t.Errorf("Glob(%q, %q) = %v", tc.pattern, tc.s, got)
		}
	}
}

func TestPriceCap(t *testing.T) {
	fifteen := 15.0
	c := &PriceCap{OutputPerMTok: &fifteen}
	if !c.Allows(catalog.Price{Output: 15_000_000}) || c.Allows(catalog.Price{Output: 15_000_001}) {
		t.Error("the cap is inclusive and exact")
	}
	if !(*PriceCap)(nil).Allows(catalog.Price{Output: 1 << 40}) {
		t.Error("no cap allows anything")
	}
}
