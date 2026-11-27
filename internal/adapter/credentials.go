package adapter

import (
	"fmt"
	"strings"
	"sync"
)

// Credentials turns a credential reference into the key:
// "env:OPENROUTER_API_KEY" from the environment, "stored:openrouter" from
// the keys operators stored in helm.
type Credentials interface {
	Resolve(ref string) (string, error)
}

// EnvCredentials resolves env:NAME references; os.Getenv in production.
type EnvCredentials func(name string) string

// Resolve implements Credentials.
func (getenv EnvCredentials) Resolve(ref string) (string, error) {
	name, ok := strings.CutPrefix(ref, "env:")
	if !ok {
		return "", fmt.Errorf("credential %q: not an env:NAME reference", ref)
	}
	key := getenv(name)
	if key == "" {
		return "", fmt.Errorf("credential %s is not set", name)
	}
	return key, nil
}

// StoredKeys holds the decrypted keys operators stored, by upstream id.
// They're decrypted once — at boot, and when someone replaces one — never
// per request, and never leave this map except to build an adapter.
type StoredKeys struct {
	mu   sync.RWMutex
	keys map[string]string
}

func NewStoredKeys() *StoredKeys { return &StoredKeys{keys: map[string]string{}} }

// Set puts (or replaces) the key for an upstream.
func (s *StoredKeys) Set(upstreamID, key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[upstreamID] = key
}

// Resolve implements Credentials for stored:<upstream id>.
func (s *StoredKeys) Resolve(ref string) (string, error) {
	id, ok := strings.CutPrefix(ref, "stored:")
	if !ok {
		return "", fmt.Errorf("credential %q: not a stored:<upstream> reference", ref)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	key, ok := s.keys[id]
	if !ok {
		return "", fmt.Errorf("no key is stored for upstream %s", id)
	}
	return key, nil
}

// Chain sends each reference to the resolver for its scheme.
type Chain struct {
	Env    EnvCredentials
	Stored *StoredKeys
}

// Resolve implements Credentials.
func (c Chain) Resolve(ref string) (string, error) {
	if strings.HasPrefix(ref, "stored:") && c.Stored != nil {
		return c.Stored.Resolve(ref)
	}
	return c.Env.Resolve(ref)
}
