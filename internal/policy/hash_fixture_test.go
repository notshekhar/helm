package policy

import (
	"encoding/json/v2"
	"os"
	"testing"
)

// testdata/policies/hashes.json pins Hash's output, and @helm/client's
// test checks its own hash against the same file — so the two sides can't
// drift apart without one of them failing.
func TestHashesMatchTheSharedFixture(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/policies/hashes.json")
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]string
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	for name, hash := range want {
		body, err := os.ReadFile("../../testdata/policies/" + name)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Hash(body)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got != hash {
			t.Errorf("%s: hash %s, fixture says %s", name, got, hash)
		}
	}
}
