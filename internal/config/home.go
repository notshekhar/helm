package config

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Home is helm's own folder, ~/.helm unless HELM_HOME says otherwise. It
// holds .env, the key-encryption key `helm start` makes, and the catalog
// cache.
func Home(getenv Getenv) (string, error) {
	if home := getenv("HELM_HOME"); home != "" {
		return home, nil
	}
	user, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding the home folder: %w", err)
	}
	return filepath.Join(user, ".helm"), nil
}

// LoadEnvFile sets each KEY=VALUE line of path that the environment
// doesn't already set, so a real variable always wins over the file. A
// missing file is fine; blank lines and # comments are skipped, and one
// pair of quotes around a value is dropped.
func LoadEnvFile(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		key, value, ok, err := envLine(sc.Text())
		if err != nil {
			return fmt.Errorf("%s line %d: %w", path, n, err)
		}
		if _, set := os.LookupEnv(key); ok && !set {
			os.Setenv(key, value)
		}
	}
	return sc.Err()
}

// envLine reads one line; ok is false for a blank line or a comment.
func envLine(line string) (key, value string, ok bool, err error) {
	line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export "))
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false, nil
	}
	key, value, found := strings.Cut(line, "=")
	key = strings.TrimSpace(key)
	if !found || key == "" {
		return "", "", false, errors.New("want KEY=VALUE")
	}
	value = strings.TrimSpace(value)
	if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
		value = value[1 : len(value)-1]
	}
	return key, value, true, nil
}
