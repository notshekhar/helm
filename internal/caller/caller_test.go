package caller

import (
	"context"
	"strings"
	"testing"
)

func newSecret(t *testing.T) (string, string) {
	t.Helper()
	secret, hash, err := NewSecret()
	if err != nil {
		t.Fatal(err)
	}
	return secret, hash
}

// registry parses spec the way serve does with HELM_CALLER_SECRETS.
func registry(spec string) (*Registry, error) {
	secrets, err := ParseSecrets(spec)
	if err != nil {
		return nil, err
	}
	return NewRegistry(secrets)
}

func TestIdentify(t *testing.T) {
	oboe, oboeHash := newSecret(t)
	market, marketHash := newSecret(t)
	reg, err := registry("oboe:" + oboeHash + ", market:" + marketHash)
	if err != nil {
		t.Fatal(err)
	}
	for secret, want := range map[string]ID{oboe: "oboe", market: "market"} {
		if got, ok := reg.Identify(secret); !ok || got != want {
			t.Errorf("Identify = %q, %v; want %q", got, ok, want)
		}
	}
	if _, ok := reg.Identify("helm_cs_not-a-real-secret"); ok {
		t.Error("an unknown secret must not identify a caller")
	}
}

func TestRotationKeepsBothSecretsLive(t *testing.T) {
	oldSecret, oldHash := newSecret(t)
	newSecretValue, newHash := newSecret(t)
	reg, err := registry("oboe:" + oldHash + ",oboe:" + newHash)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{oldSecret, newSecretValue} {
		if id, ok := reg.Identify(s); !ok || id != "oboe" {
			t.Errorf("during rotation both secrets must work, got %q %v", id, ok)
		}
	}
}

func TestParseSecretsRejects(t *testing.T) {
	_, hash := newSecret(t)
	cases := map[string]string{
		"no colon":    "oboe" + hash,
		"no name":     ":" + hash,
		"short hash":  "oboe:abcd",
		"not hex":     "oboe:" + strings.Repeat("z", 64),
		"shared hash": "oboe:" + hash + ",market:" + hash,
	}
	for name, spec := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := registry(spec); err == nil {
				t.Fatalf("%q should be refused", spec)
			}
		})
	}
}

func TestNewSecretShape(t *testing.T) {
	a, _ := newSecret(t)
	b, _ := newSecret(t)
	if !strings.HasPrefix(a, "helm_cs_") || a == b {
		t.Fatalf("secrets must carry the prefix and differ: %q %q", a, b)
	}
}

func TestContext(t *testing.T) {
	ctx := WithID(context.Background(), "market")
	if id, ok := FromContext(ctx); !ok || id != "market" {
		t.Fatalf("got %q %v", id, ok)
	}
	if _, ok := FromContext(context.Background()); ok {
		t.Fatal("a bare context has no caller")
	}
}
