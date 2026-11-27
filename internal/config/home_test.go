package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadEnvFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	os.WriteFile(path, []byte(`# helm's settings
OPENROUTER_API_KEY=sk-from-file
export HELM_TEST_QUOTED="two words"
HELM_TEST_REAL=from-file

`), 0o600)
	t.Setenv("HELM_TEST_REAL", "from-env")
	t.Setenv("OPENROUTER_API_KEY", "")
	os.Unsetenv("OPENROUTER_API_KEY")
	t.Setenv("HELM_TEST_QUOTED", "")
	os.Unsetenv("HELM_TEST_QUOTED")

	if err := LoadEnvFile(path); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"OPENROUTER_API_KEY": "sk-from-file",
		"HELM_TEST_QUOTED":   "two words",
		"HELM_TEST_REAL":     "from-env", // the real environment wins
	} {
		if got := os.Getenv(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if err := LoadEnvFile(filepath.Join(t.TempDir(), "missing")); err != nil {
		t.Errorf("a missing file is fine: %v", err)
	}
}

func TestLoadEnvFileRefusesABadLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	os.WriteFile(path, []byte("JUST_A_NAME\n"), 0o600)
	if LoadEnvFile(path) == nil {
		t.Error("a line with no = should be refused")
	}
}
