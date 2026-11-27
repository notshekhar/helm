package catalog

import (
	"regexp"
	"strings"
	"unicode"
)

// ModelID is a public model id: "anthropic/claude-sonnet-5-5". It names a
// vendor and a model, never a provider, and never changes once stored.
type ModelID string

// freeSuffix marks a rate-limited free tier (openrouter ":free", vercel
// "-free"). It stays in the public id so policies can deny "*:free".
const freeSuffix = ":free"

// publicID derives the public id for one upstream listing.
//
// models.dev's canonical id names the base model shared across providers,
// so openrouter's "anthropic/claude-sonnet-5.5" and Anthropic's own
// "claude-sonnet-5-5" both become "anthropic/claude-sonnet-5-5". But the
// canonical id also groups variants (-fast, -pro, dated snapshots), which
// are different products at different prices, so a listing keeps its own
// name unless it *is* the base model or an abbreviation of it.
func publicID(upstreamModel, canonical string) (ModelID, bool) {
	base, free := cutFree(upstreamModel)
	vendor, name, prefixed := strings.Cut(base, "/")
	if !prefixed {
		vendor, name = "", base
	}
	cVendor, cName, hasCanonical := strings.Cut(canonical, "/")

	switch {
	case hasCanonical && (!prefixed || abbreviates(normalize(name), normalize(cName))):
		// A bare id (groq's "llama-3.3-70b-versatile") or the base model
		// itself: trust the canonical id entirely.
		vendor, name = cVendor, cName
	case hasCanonical:
		// A variant: the canonical vendor (vercel's "zai" is "zhipuai"),
		// its own name.
		vendor = cVendor
	case !prefixed:
		// No vendor anywhere: we can't say whose model this is.
		return "", false
	}
	id := normalize(vendor) + "/" + normalize(name)
	if free {
		id += freeSuffix
	}
	return ModelID(id), true
}

// abbreviates reports whether name is the canonical name or a shorter form
// of it ending on a word boundary ("nemotron-3-5-super-vl" for
// "nemotron-3-5-super-vl-120b-a12b"). A name is never stretched to a dated
// snapshot: "claude-sonnet-4-5" is the vendor's alias for the latest one,
// even where models.dev points it at "claude-sonnet-4-5-20250929".
func abbreviates(name, canonical string) bool {
	if name == canonical {
		return true
	}
	rest, ok := strings.CutPrefix(canonical, name+"-")
	return ok && !dateSuffix.MatchString(rest)
}

var dateSuffix = regexp.MustCompile(`^\d{4}-?\d{2}-?\d{2}$`)

func cutFree(id string) (string, bool) {
	for _, suffix := range []string{":free", "-free"} {
		if base, ok := strings.CutSuffix(id, suffix); ok {
			return base, true
		}
	}
	return id, false
}

// normalize lower-cases and writes version dots as dashes ("4.5" → "4-5"),
// the form vendors use in their own APIs.
func normalize(s string) string {
	r := []rune(strings.ToLower(s))
	for i, c := range r {
		if c == '.' && i > 0 && i < len(r)-1 && unicode.IsDigit(r[i-1]) && unicode.IsDigit(r[i+1]) {
			r[i] = '-'
		}
	}
	return string(r)
}
