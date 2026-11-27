package upstream

import (
	"strings"
	"testing"
)

func TestDefaultSeedIsValid(t *testing.T) {
	ups, err := DefaultSeed()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, u := range ups {
		ids = append(ids, u.ID)
		if !u.Enabled {
			t.Errorf("%s: seeded upstreams start enabled", u.ID)
		}
	}
	if got := strings.Join(ids, ","); got != "openrouter,vercel,groq,inception" {
		t.Fatalf("seed must hold oboe's four upstreams in order, got %s", got)
	}
}

func TestParseSeedRejects(t *testing.T) {
	ok := `"adapter":"openaicompat","baseURL":"https://x.test/v1","credential":"env:K"`
	cases := map[string]string{
		"bad id":          `[{"id":"Open Router",` + ok + `}]`,
		"unknown adapter": `[{"id":"a","adapter":"telepathy","baseURL":"https://x.test","credential":"env:K"}]`,
		"bad url":         `[{"id":"a","adapter":"openaicompat","baseURL":"ftp://x","credential":"env:K"}]`,
		"literal key":     `[{"id":"a","adapter":"openaicompat","baseURL":"https://x.test","credential":"sk-live-123"}]`,
		"empty env ref":   `[{"id":"a","adapter":"openaicompat","baseURL":"https://x.test","credential":"env:"}]`,
		"duplicate":       `[{"id":"a",` + ok + `},{"id":"a",` + ok + `}]`,
		"unknown field":   `[{"id":"a",` + ok + `,"apiKey":"sk-123"}]`,
	}
	for name, seed := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseSeed([]byte(seed)); err == nil {
				t.Fatalf("seed should be refused: %s", seed)
			}
		})
	}
}
