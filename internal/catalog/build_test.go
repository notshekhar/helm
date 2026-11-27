package catalog

import "testing"

func chat(name, canonical string) RawModel {
	return RawModel{Name: name, Canonical: canonical, Cost: &RawCost{Input: 1, Output: 2}}
}

func TestBuildMergesUpstreamsIntoOneModel(t *testing.T) {
	raw := Raw{
		"openrouter": {Models: map[string]RawModel{"anthropic/claude-sonnet-5.5": chat("Claude Sonnet 5.5", "anthropic/claude-sonnet-5-5")}},
		"vercel":     {Models: map[string]RawModel{"anthropic/claude-sonnet-5.5": chat("Claude Sonnet 5.5", "anthropic/claude-sonnet-5-5")}},
	}
	cat := Build(raw, listed("vercel", "openrouter"), nil)

	eps := cat.Endpoints("anthropic/claude-sonnet-5-5")
	if len(eps) != 2 || eps[0].Upstream != "vercel" || eps[1].Upstream != "openrouter" {
		t.Fatalf("want two endpoints in source order, got %+v", eps)
	}
	if eps[0].ID() != "anthropic/claude-sonnet-5-5@vercel" {
		t.Errorf("endpoint id: %s", eps[0].ID())
	}
}

func TestBuildSkipsAndReports(t *testing.T) {
	noPrice := RawModel{Name: "x", Canonical: "acme/x"}
	raw := Raw{"openrouter": {Models: map[string]RawModel{
		"openai/gpt-oss-safeguard-20b": chat("guard", "openai/gpt-oss-safeguard-20b"),
		"openrouter/auto":              chat("auto", ""),
		"~anthropic/claude-latest":     chat("latest", "anthropic/claude-latest"),
		"acme/live":                    {Name: "live", Type: "realtime", Cost: &RawCost{}},
		"acme/x":                       noPrice,
		"acme/odd":                     {Name: "odd", Type: "hologram", Cost: &RawCost{}},
		"bare-model":                   chat("bare", ""),
	}}}
	cat := Build(raw, listed("openrouter"), nil)

	if n := cat.EndpointCount(); n != 0 {
		t.Fatalf("nothing here should be served, got %d endpoints: %v", n, cat.Models())
	}
	reasons := map[string]string{}
	for _, u := range cat.Unmapped() {
		reasons[u.UpstreamModel] = u.Reason
	}
	want := map[string]string{
		"acme/x":     "no price",
		"acme/odd":   "unknown model type hologram",
		"bare-model": "no vendor and no canonical id",
	}
	for id, reason := range want {
		if reasons[id] != reason {
			t.Errorf("%s: reason %q, want %q", id, reasons[id], reason)
		}
	}
	if len(reasons) != len(want) {
		t.Errorf("safeguard, openrouter/*, ~latest and realtime are skipped quietly; unmapped = %v", reasons)
	}
}

func TestBuildRefusesTwoListingsForOnePublicID(t *testing.T) {
	raw := Raw{"vercel": {Models: map[string]RawModel{
		"meta/llama-4":       chat("Llama 4", "meta/llama-4"),
		"meta-llama/llama-4": chat("Llama 4 again", "meta/llama-4"),
	}}}
	cat := Build(raw, listed("vercel"), nil)
	if n := len(cat.Endpoints("meta/llama-4")); n != 1 {
		t.Fatalf("one upstream gets one endpoint per public model, got %d", n)
	}
	if len(cat.Unmapped()) != 1 {
		t.Fatalf("the second listing must be reported, got %+v", cat.Unmapped())
	}
}

func TestResolve(t *testing.T) {
	raw := Raw{
		"openrouter": {Models: map[string]RawModel{"anthropic/claude-sonnet-4.5": chat("Sonnet 4.5", "anthropic/claude-sonnet-4-5")}},
		"groq":       {Models: map[string]RawModel{"llama-3.3-70b-versatile": chat("Llama", "meta/llama-3.3-70b-instruct")}},
	}
	cat := Build(raw, listed("openrouter", "groq"), nil)

	for in, want := range map[string]ModelID{
		"anthropic/claude-sonnet-4-5": "anthropic/claude-sonnet-4-5", // public id
		"anthropic/claude-sonnet-4.5": "anthropic/claude-sonnet-4-5", // the id oboe stored
		"llama-3.3-70b-versatile":     "meta/llama-3-3-70b-instruct",
	} {
		if got, ok := cat.Resolve(in); !ok || got != want {
			t.Errorf("Resolve(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	if _, ok := cat.Resolve("nobody/serves-this"); ok {
		t.Error("an unknown id must not resolve")
	}
}

func TestResolveRefusesAnAmbiguousLegacyID(t *testing.T) {
	raw := Raw{
		"a": {Models: map[string]RawModel{"shared-id": chat("A", "acme/model-a")}},
		"b": {Models: map[string]RawModel{"shared-id": chat("B", "other/model-b")}},
	}
	cat := Build(raw, listed("a", "b"), nil)
	if got, ok := cat.Resolve("shared-id"); ok {
		t.Fatalf("one legacy id naming two different models must not resolve, got %q", got)
	}
}

// An "image" model that also reads and writes text is called through chat
// completions, so it's a language model; a pure image generator isn't.
func TestImageModelsThatChat(t *testing.T) {
	chatty := chat("Flash Image", "google/gemini-2-5-flash-image")
	chatty.Type, chatty.Modalities = "image", RawModalities{Input: []string{"text", "image"}, Output: []string{"text", "image"}}
	painter := chat("Painter", "acme/painter")
	painter.Type, painter.Modalities = "image", RawModalities{Input: []string{"text"}, Output: []string{"image"}}
	cat := Build(Raw{"openrouter": {Models: map[string]RawModel{"google/gemini-2.5-flash-image": chatty, "acme/painter": painter}}},
		[]Source{{Upstream: "openrouter", CatalogKey: "openrouter"}}, nil)

	if k := cat.Endpoints("google/gemini-2-5-flash-image")[0].Kind; k != KindLanguage {
		t.Errorf("chatting image model: %s", k)
	}
	if k := cat.Endpoints("acme/painter")[0].Kind; k != KindImage {
		t.Errorf("pure image model: %s", k)
	}
}

// listed is one source per id, each listed by the models.dev provider of
// the same name.
func listed(ids ...string) []Source {
	out := make([]Source, 0, len(ids))
	for _, id := range ids {
		out = append(out, Source{Upstream: id, CatalogKey: id})
	}
	return out
}
