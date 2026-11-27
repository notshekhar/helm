package catalog

import (
	"encoding/json/v2"
	"os"
	"regexp"
	"testing"
)

// oboeSources are the four upstreams oboe uses today.
var oboeSources = []Source{
	{Upstream: "openrouter", CatalogKey: "openrouter"},
	{Upstream: "vercel", CatalogKey: "vercel"},
	{Upstream: "groq", CatalogKey: "groq"},
	{Upstream: "inception", CatalogKey: "inception"},
}

func embeddedCatalog(t *testing.T) (Raw, *Catalog) {
	t.Helper()
	raw, err := Embedded()
	if err != nil {
		t.Fatal(err)
	}
	if raw.ModelCount() < minModels {
		t.Fatalf("embedded snapshot lists only %d models", raw.ModelCount())
	}
	return raw, Build(raw, oboeSources, nil)
}

// Spot checks against the real snapshot. When `helm catalog fetch` updates
// it, a failure here is a mapping change to review, not noise.
func TestEmbeddedSnapshotMapping(t *testing.T) {
	_, cat := embeddedCatalog(t)
	cases := map[ModelID][]string{ // public model → upstreams expected to serve it
		"anthropic/claude-sonnet-5-5":    {"openrouter", "vercel"},
		"meta/llama-3-3-70b-instruct":    {"groq"},
		"anthropic/claude-opus-4-8-fast": {"vercel"},
		"inception/mercury-2":            {"inception"},
	}
	for model, upstreams := range cases {
		served := map[string]bool{}
		for _, ep := range cat.Endpoints(model) {
			served[ep.Upstream] = true
		}
		for _, up := range upstreams {
			if !served[up] {
				t.Errorf("%s should be served by %s; served by %v", model, up, served)
			}
		}
	}
}

var publicIDShape = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*/[a-z0-9][a-z0-9._-]*(:free)?$`)

func TestEmbeddedSnapshotInvariants(t *testing.T) {
	_, cat := embeddedCatalog(t)
	for _, m := range cat.Models() {
		if !publicIDShape.MatchString(string(m)) {
			t.Errorf("public id %q isn't vendor/name in lower case", m)
		}
		seen := map[string]bool{}
		for _, ep := range cat.Endpoints(m) {
			if seen[ep.Upstream] {
				t.Errorf("%s has two endpoints on %s", m, ep.Upstream)
			}
			seen[ep.Upstream] = true
		}
	}
}

// Every model id oboe has stored in chats must still resolve, as long as
// models.dev still lists it — a model a provider has retired can't be
// served by anyone.
func TestOboeStoredIDsResolve(t *testing.T) {
	raw, cat := embeddedCatalog(t)
	data, err := os.ReadFile("../../testdata/oboe/model_ids.json")
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string][]string // oboe backend → ids
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	checked := 0
	for backend, ids := range stored {
		for _, id := range ids {
			m, listed := raw[backend].Models[id]
			if !listed || skipReason(id, m) != "" {
				continue
			}
			checked++
			public, ok := cat.Resolve(id)
			if !ok {
				t.Errorf("%s %q no longer resolves", backend, id)
				continue
			}
			if !servedBy(cat, public, backend) {
				t.Errorf("%s %q resolves to %s, which %s doesn't serve", backend, id, public, backend)
			}
		}
	}
	if checked < 100 {
		t.Fatalf("only %d oboe ids checked; the fixture or snapshot looks wrong", checked)
	}
}

func servedBy(cat *Catalog, m ModelID, upstream string) bool {
	for _, ep := range cat.Endpoints(m) {
		if ep.Upstream == upstream {
			return true
		}
	}
	return false
}
