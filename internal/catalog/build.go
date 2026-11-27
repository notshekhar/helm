package catalog

import (
	"maps"
	"slices"
	"strings"
)

// Source says where one upstream's models come from: the models.dev
// provider that lists them, its own explicit rows, or both.
type Source struct {
	Upstream   string     // "openrouter", "vercel-key-2"
	CatalogKey string     // models.dev provider: "openrouter"; "" for none
	Models     []Explicit // upstream_models rows
	Free       bool       // a subscription: every endpoint costs 0
}

// Build makes a catalog for the given upstreams. Order matters: endpoints
// of a model are listed in source order, models.dev listings first, then
// explicit rows (which take their defaults from those listings).
func Build(raw Raw, sources []Source, overrides Overrides) *Catalog {
	b := builder{
		cat:       &Catalog{endpoints: map[ModelID][]Endpoint{}, legacy: map[string]ModelID{}},
		conflict:  map[string]bool{},
		overrides: overrides,
	}
	for _, src := range sources {
		if src.CatalogKey != "" {
			b.addUpstream(src, raw[src.CatalogKey].Models)
		}
	}
	for _, src := range sources {
		b.addExplicit(src)
	}
	return b.cat
}

type builder struct {
	cat       *Catalog
	conflict  map[string]bool // legacy ids claimed by two different public models
	overrides Overrides
}

func (b *builder) addUpstream(src Source, models map[string]RawModel) {
	taken := map[ModelID]string{} // public id → the upstream id that claimed it
	for _, id := range slices.Sorted(maps.Keys(models)) {
		m := models[id]
		if reason := skipReason(id, m); reason != "" {
			if reason != quietSkip {
				b.unmapped(src, id, reason)
			}
			continue
		}
		public, ok := publicID(id, m.Canonical)
		if !ok {
			b.unmapped(src, id, "no vendor and no canonical id")
			continue
		}
		if other, dup := taken[public]; dup {
			b.unmapped(src, id, "same public id as "+other)
			continue
		}
		taken[public] = id
		b.serve(src, endpointFrom(src.Upstream, id, public, m))
	}
}

// serve adds ep once the upstream's pricing and the overrides are applied.
func (b *builder) serve(src Source, ep Endpoint) {
	if src.Free {
		ep.Price = Price{}
	}
	ep, served := b.overrides.apply(ep)
	if !served {
		b.unmapped(src, ep.UpstreamModel, "hidden by an override")
		return
	}
	b.addEndpoint(ep)
}

func (b *builder) addEndpoint(ep Endpoint) {
	b.cat.endpoints[ep.Model] = append(b.cat.endpoints[ep.Model], ep)
	legacyID := ep.UpstreamModel
	if b.conflict[legacyID] || legacyID == string(ep.Model) {
		return
	}
	if prev, seen := b.cat.legacy[legacyID]; seen && prev != ep.Model {
		// Two upstreams use one id for different models: refuse to guess.
		delete(b.cat.legacy, legacyID)
		b.conflict[legacyID] = true
		return
	}
	b.cat.legacy[legacyID] = ep.Model
}

func (b *builder) unmapped(src Source, id, reason string) {
	b.cat.unmapped = append(b.cat.unmapped, Unmapped{Upstream: src.Upstream, UpstreamModel: id, Reason: reason})
}

// quietSkip marks listings helm never serves by design; they don't belong
// on the operator's "unmapped" list.
const quietSkip = "-"

// skipReason says why a listing isn't served, or "" to serve it.
func skipReason(id string, m RawModel) string {
	switch {
	case strings.Contains(id, "safeguard"):
		return quietSkip // moderation classifiers, not models to chat with
	case strings.HasPrefix(id, "openrouter/"):
		return quietSkip // openrouter's own routers; routing is helm's job
	case strings.HasPrefix(id, "~"):
		return quietSkip // moving "-latest" aliases; a public id must never change meaning
	case m.Type == "realtime":
		return quietSkip // live sessions aren't planned
	case kindOf(m) == "":
		return "unknown model type " + m.Type
	case m.Cost == nil:
		return "no price" // we can't record what it costs us
	}
	return ""
}

func kindOf(m RawModel) Kind {
	switch m.Type {
	case "", "chat":
		return KindLanguage
	case "embedding":
		return KindEmbedding
	case "reranking":
		return KindRerank
	case "image":
		if chatsToo(m) {
			return KindLanguage
		}
		return KindImage
	case "speech":
		return KindSpeech
	case "transcription":
		return KindTranscription
	case "video":
		return KindVideo
	}
	return ""
}

// chatsToo: an "image" model that reads and writes text (gemini-2.5-flash-
// image, gpt-5-image) is a chat model that can also return pictures. It's
// called through chat completions, so it routes as a language model.
func chatsToo(m RawModel) bool {
	return slices.Contains(m.Modalities.Input, "text") && slices.Contains(m.Modalities.Output, "text")
}

func endpointFrom(upstream, id string, public ModelID, m RawModel) Endpoint {
	return Endpoint{
		Model:         public,
		Upstream:      upstream,
		UpstreamModel: id,
		Name:          m.Name,
		Kind:          kindOf(m),
		ReleaseDate:   m.ReleaseDate,
		Deprecated:    m.Status == "deprecated",
		Price:         priceFrom(*m.Cost),
		Limits:        Limits{Context: m.Limit.Context, Output: m.Limit.Output},
		Caps: Caps{
			// models.dev omits tool_call for some capable models; assume
			// yes, as oboe does. An endpoint that rejects tools gets an
			// override once one exists.
			Tools:            m.ToolCall == nil || *m.ToolCall,
			StructuredOutput: m.StructuredOutput,
			Input:            m.Modalities.Input,
			Output:           m.Modalities.Output,
			ReasoningEfforts: reasoningEfforts(m),
		},
	}
}
