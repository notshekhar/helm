package route

import (
	"encoding/json/v2"
	"os"
	"sort"
	"testing"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/catalog"
	"github.com/notshekhar/helm/internal/policy"
	"github.com/notshekhar/helm/internal/upstream"
)

// The switch-over test (build-plan H4): under oboe-chat v1 every model id
// oboe has stored goes to exactly the backend oboe used for it, under the
// same upstream model id — through the real catalog, oboe's real ceiling
// and the request narrowing oboe sends (route.only = [backend]).
func TestOboeChatV1ReproducesOboe(t *testing.T) {
	r, raw, body := oboeRouter(t)
	hash, _ := policy.Hash(body)

	checked, unservable := 0, map[string][]string{}
	for backend, ids := range oboeStoredIDs(t) {
		for _, id := range ids {
			m, listed := raw[backend].Models[id]
			if _, ok := r.Snapshots.Current().Catalog.Resolve(id); !ok || !listed {
				continue // retired on that backend, or unpriced: TestOboeStoredIDsResolve covers these
			}
			if m.Type == "transcription" {
				t.Logf("oboe offers %s %s in chat, but it only transcribes audio: not a chat model", backend, id)
				continue
			}
			checked++
			p, err := r.prepare(Call{
				Caller: "oboe", Tenant: "oboe:user:1", PolicyHash: hash, PolicyBody: body,
				Narrow: &policy.Narrowing{Only: []string{backend}}, Model: id, Options: hello(),
			})
			if err != nil {
				unservable[Classify(err).Message] = append(unservable[Classify(err).Message], backend+" "+id)
				continue
			}
			ep := p.candidates[0]
			if len(p.candidates) != 1 || ep.Upstream != backend || ep.UpstreamModel != id || p.settings.MaxAttempts != 1 {
				t.Errorf("%s %s: got %d candidates, first %s as %q", backend, id, len(p.candidates), ep.ID(), ep.UpstreamModel)
			}
		}
	}
	reportUnservable(t, unservable)
	if checked < 300 {
		t.Fatalf("only %d ids checked; fixture or snapshot looks wrong", checked)
	}
	t.Logf("%d oboe model ids route exactly as before", checked)
}

func oboeRouter(t *testing.T) (*Router, catalog.Raw, []byte) {
	t.Helper()
	raw, err := catalog.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	ups, err := upstream.DefaultSeed()
	if err != nil {
		t.Fatal(err)
	}
	ceilings, err := caller.DefaultCeilings()
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile("../../testdata/policies/oboe-chat-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	return New(Deps{Snapshots: holderWith(raw, ups, ceilings)}), raw, body
}

func oboeStoredIDs(t *testing.T) map[string][]string {
	t.Helper()
	data, err := os.ReadFile("../../testdata/oboe/model_ids.json")
	if err != nil {
		t.Fatal(err)
	}
	var ids map[string][]string
	if err := json.Unmarshal(data, &ids); err != nil {
		t.Fatal(err)
	}
	return ids
}

func reportUnservable(t *testing.T, byReason map[string][]string) {
	t.Helper()
	reasons := make([]string, 0, len(byReason))
	for r := range byReason {
		reasons = append(reasons, r)
	}
	sort.Strings(reasons)
	for _, r := range reasons {
		t.Errorf("%d oboe models no longer servable: %s — e.g. %v", len(byReason[r]), r, byReason[r][:min(3, len(byReason[r]))])
	}
}
