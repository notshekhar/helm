package policy

import (
	"errors"
	"slices"
	"testing"
)

func TestSeededDefaultValidates(t *testing.T) {
	seeded, err := Seeded()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(seeded, func(p *Policy) bool { return p.Name == "default" })
	if i < 0 {
		t.Fatal("the default policy is seeded")
	}
	if err := seeded[i].Validate(testCatalog(), testUpstreams); err != nil {
		t.Fatal(err)
	}
}

func TestHashIgnoresKeyOrderAndSpace(t *testing.T) {
	a, _ := Hash([]byte(`{"name":"x","models":["*"]}`))
	b, _ := Hash([]byte("{ \"models\": [\"*\"],\n  \"name\": \"x\" }"))
	if a != b || len(a) != len("sha256:")+64 {
		t.Errorf("%s vs %s", a, b)
	}
}

func TestInline(t *testing.T) {
	c := NewInlineCache()
	body := []byte(`{"name":"oboe-chat","models":["*"]}`)
	hash, _ := Hash(body)
	validate := func(p *Policy) error { return p.Validate(testCatalog(), testUpstreams) }

	if _, _, err := c.Get(hash, nil, 1, validate); !errors.Is(err, ErrHashUnknown) {
		t.Fatalf("an unseen hash without a body: %v", err)
	}
	if p, fresh, err := c.Get(hash, body, 1, validate); err != nil || p.Name != "oboe-chat" || !fresh {
		t.Fatalf("first sight with body: %v %v", fresh, err)
	}
	if _, fresh, err := c.Get(hash, nil, 1, validate); err != nil || fresh {
		t.Errorf("cached now, the body isn't needed: %v %v", fresh, err)
	}
	if _, _, err := c.Get(hash, nil, 2, validate); !errors.Is(err, ErrHashUnknown) {
		t.Errorf("a new snapshot checks the policy again: %v", err)
	}
	if _, _, err := c.Get("sha256:00", body, 1, validate); !errors.Is(err, ErrHashMismatch) {
		t.Errorf("a body that doesn't match its hash: %v", err)
	}
}

func TestInvalidInlineIsNotCached(t *testing.T) {
	c := NewInlineCache()
	bad := []byte(`{"name":"x","models":["acme/*"]}`)
	hash, _ := Hash(bad)
	validate := func(p *Policy) error { return p.Validate(testCatalog(), testUpstreams) }
	if _, _, err := c.Get(hash, bad, 1, validate); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, _, err := c.Get(hash, nil, 1, validate); !errors.Is(err, ErrHashUnknown) {
		t.Errorf("an invalid policy must not be cached: %v", err)
	}
}
