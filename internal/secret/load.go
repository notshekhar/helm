package secret

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
)

// LoadKeyring reads HELM_KEK and, during a rotation, HELM_KEK_NEXT. Each
// is the key itself (64 hex characters, or base64 of 32 bytes) or a path
// to a file holding it — for secret managers that mount files. With no
// HELM_KEK it returns ErrNoKEK: helm then runs with env: credentials only.
func LoadKeyring(getenv func(string) string) (*Keyring, error) {
	current, err := readKEK(getenv("HELM_KEK"))
	if err != nil {
		return nil, fmt.Errorf("HELM_KEK: %w", err)
	}
	if current == nil {
		return nil, ErrNoKEK
	}
	next, err := readKEK(getenv("HELM_KEK_NEXT"))
	if err != nil {
		return nil, fmt.Errorf("HELM_KEK_NEXT: %w", err)
	}
	return NewKeyring(current, next)
}

func readKEK(value string) ([]byte, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	if strings.HasPrefix(value, "/") || strings.HasPrefix(value, ".") {
		data, err := os.ReadFile(value)
		if err != nil {
			return nil, err
		}
		value = strings.TrimSpace(string(data))
	}
	if key, err := hex.DecodeString(value); err == nil && len(key) == KeySize {
		return key, nil
	}
	if key, err := base64.StdEncoding.DecodeString(value); err == nil && len(key) == KeySize {
		return key, nil
	}
	return nil, fmt.Errorf("want %d bytes as hex or base64 (make one: openssl rand -hex 32)", KeySize)
}
