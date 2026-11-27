package secret

import (
	"bytes"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func key(b byte) []byte { return bytes.Repeat([]byte{b}, KeySize) }

func ring(t *testing.T, current, next []byte) *Keyring {
	t.Helper()
	k, err := NewKeyring(current, next)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestSealOpens(t *testing.T) {
	k := ring(t, key(1), nil)
	sealed, err := k.Seal([]byte("sk-or-secret"), "upstream:openrouter")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sealed, "sk-or") {
		t.Fatal("plaintext in the sealed value")
	}
	got, err := k.Open(sealed, "upstream:openrouter")
	if err != nil || string(got) != "sk-or-secret" {
		t.Fatalf("open: %q %v", got, err)
	}
	// Moved onto another row: refused.
	if _, err := k.Open(sealed, "upstream:vercel"); !errors.Is(err, ErrCorrupt) {
		t.Errorf("other row: %v", err)
	}
	if _, err := ring(t, key(2), nil).Open(sealed, "upstream:openrouter"); !errors.Is(err, ErrUnknownKEK) {
		t.Errorf("other KEK: %v", err)
	}
}

// The rotation the docs describe: add HELM_KEK_NEXT, rewrap, swap, drop
// the old KEK — and the value still opens at every step.
func TestKEKRotation(t *testing.T) {
	old := ring(t, key(1), nil)
	sealed, _ := old.Seal([]byte("v"), "a")

	rotating := ring(t, key(1), key(2))
	rewrapped, err := rotating.Rewrap(sealed)
	if err != nil {
		t.Fatal(err)
	}
	if SealedBy(rewrapped) == SealedBy(sealed) {
		t.Fatal("rewrap kept the old KEK")
	}
	for name, k := range map[string]*Keyring{"during": rotating, "after swap": ring(t, key(2), nil)} {
		if got, err := k.Open(rewrapped, "a"); err != nil || string(got) != "v" {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	// A value sealed during the rotation already uses the next KEK.
	fresh, _ := rotating.Seal([]byte("w"), "b")
	if SealedBy(fresh) != SealedBy(rewrapped) {
		t.Error("new values must be sealed by the next KEK")
	}
}

func TestLoadKeyring(t *testing.T) {
	hexKey := hex.EncodeToString(key(7))
	file := filepath.Join(t.TempDir(), "kek")
	os.WriteFile(file, []byte(hexKey+"\n"), 0o600)
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

	if _, err := LoadKeyring(env(nil)); !errors.Is(err, ErrNoKEK) {
		t.Errorf("unset: %v", err)
	}
	for _, v := range []string{hexKey, file} {
		k, err := LoadKeyring(env(map[string]string{"HELM_KEK": v}))
		if err != nil || k.Rotating() {
			t.Errorf("%s: %v", v, err)
		}
	}
	if _, err := LoadKeyring(env(map[string]string{"HELM_KEK": "short"})); err == nil {
		t.Error("a short key must be refused")
	}
}
