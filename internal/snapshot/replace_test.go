package snapshot

import (
	"strings"
	"testing"

	"github.com/notshekhar/helm/internal/caller"
	"github.com/notshekhar/helm/internal/policy"
)

func mustPolicy(t *testing.T, body string) *policy.Policy {
	t.Helper()
	p, err := policy.Parse([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func registryFor(t *testing.T, id caller.ID) (*caller.Registry, string) {
	t.Helper()
	secret, hashHex, err := caller.NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := caller.ParseHash(hashHex)
	r, err := caller.NewRegistry([]caller.Secret{{Caller: id, Hash: hash}})
	if err != nil {
		t.Fatal(err)
	}
	return r, secret
}

// An edit that fails a check never serves: the old snapshot stays, and
// the reason is kept until a good edit replaces it.
func TestReplaceRefusesAnInvalidEdit(t *testing.T) {
	h := holder(t, rawWith(3), acme)
	good := Config{Upstreams: acme, Policies: []*policy.Policy{mustPolicy(t, `{"name":"chat","models":["acme/*"]}`)}}
	if _, err := h.Replace(good); err != nil {
		t.Fatal(err)
	}

	bad := good
	bad.Policies = []*policy.Policy{mustPolicy(t, `{"name":"chat","models":["nobody/*"]}`)}
	if _, err := h.Replace(bad); err == nil {
		t.Fatal("a policy matching no model must be refused")
	}
	if h.Current().Version != 2 || h.Current().Policies["chat"].Models[0] != "acme/*" {
		t.Fatal("the refused edit replaced the serving policy")
	}
	if err := h.LastError(); err == nil || !strings.Contains(err.Error(), "chat") {
		t.Fatalf("LastError = %v, want the refused policy named", err)
	}
	if _, err := h.Replace(good); err != nil || h.LastError() != nil {
		t.Fatalf("a good edit clears the error: %v %v", err, h.LastError())
	}
}

func TestReplaceSwapsCallerSecrets(t *testing.T) {
	h := holder(t, rawWith(3), acme)
	reg, secret := registryFor(t, "oboe")
	if _, ok := h.Identify(secret); ok {
		t.Fatal("not live yet")
	}
	ceilings := map[caller.ID]caller.Ceiling{"oboe": {Upstreams: []string{"*"}, Models: []string{"*"}, Tenants: []string{"oboe:*"}}}
	if _, err := h.Replace(Config{Upstreams: acme, Callers: reg, Ceilings: ceilings}); err != nil {
		t.Fatal(err)
	}
	if id, ok := h.Identify(secret); !ok || id != "oboe" {
		t.Fatalf("after reload: %q %v", id, ok)
	}
	if _, err := h.Replace(Config{Upstreams: acme, Callers: reg}); err == nil {
		t.Fatal("a caller with a secret but no ceiling must be refused")
	}
}

// A models.dev refresh that drops a model a named policy needs is refused
// like any other bad build.
func TestReplaceCatalogChecksPolicies(t *testing.T) {
	h := holder(t, rawWith(100), acme)
	pinned := Config{Upstreams: acme, Policies: []*policy.Policy{mustPolicy(t, `{"name":"pin","models":["acme/m99"]}`)}}
	if _, err := h.Replace(pinned); err != nil {
		t.Fatal(err)
	}
	if _, err := h.ReplaceCatalog(rawWith(95)); err == nil || !strings.Contains(err.Error(), "pin") {
		t.Fatal("acme/m99 is gone; the pinned policy would break")
	}
	if _, err := h.ReplaceCatalog(rawWith(120)); err != nil {
		t.Fatalf("a catalog that keeps the model: %v", err)
	}
	if h.Current().Policies["pin"] == nil {
		t.Fatal("a catalog refresh keeps the operator config")
	}
}
