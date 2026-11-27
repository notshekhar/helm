// Package caller identifies which of our backends (oboe, market, internal)
// is calling helm. helm has no users; a caller is known by its secret.
package caller

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
)

// ID names a caller: "oboe", "market", "internal".
type ID string

// secretPrefix makes a leaked secret easy for secret scanners to spot.
const secretPrefix = "helm_cs_"

// Hash is the sha256 of a caller secret: all helm ever keeps of one.
type Hash = [sha256.Size]byte

// Secret is one live secret for a caller. A caller may have two, so a
// new secret can go live before the old one is removed.
type Secret struct {
	Caller ID
	Hash   Hash
}

// Registry maps secret hashes to callers. helm keeps only hashes, so a
// config dump never reveals a usable secret.
type Registry struct {
	byHash map[Hash]ID
}

// NewRegistry indexes secrets, refusing one hash shared by two callers.
func NewRegistry(secrets []Secret) (*Registry, error) {
	r := &Registry{byHash: map[Hash]ID{}}
	for _, s := range secrets {
		if owner, taken := r.byHash[s.Hash]; taken && owner != s.Caller {
			return nil, fmt.Errorf("caller secrets: %s and %s share a secret hash", owner, s.Caller)
		}
		r.byHash[s.Hash] = s.Caller
	}
	return r, nil
}

// ParseSecrets reads HELM_CALLER_SECRETS: "oboe:<sha256 hex>,market:<sha256 hex>".
func ParseSecrets(spec string) ([]Secret, error) {
	var out []Secret
	for entry := range strings.SplitSeq(spec, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		id, hash, err := parseEntry(entry)
		if err != nil {
			return nil, err
		}
		out = append(out, Secret{Caller: id, Hash: hash})
	}
	return out, nil
}

// ParseHash reads a 64-character sha256 hex hash.
func ParseHash(hexHash string) (Hash, error) {
	var hash Hash
	raw, err := hex.DecodeString(hexHash)
	if err != nil || len(raw) != sha256.Size {
		return hash, fmt.Errorf("want a 64-character sha256 hex hash")
	}
	copy(hash[:], raw)
	return hash, nil
}

func parseEntry(entry string) (ID, Hash, error) {
	name, hexHash, ok := strings.Cut(entry, ":")
	if !ok || name == "" {
		return "", Hash{}, fmt.Errorf("caller secrets: want id:<sha256 hex>, got %q", entry)
	}
	hash, err := ParseHash(hexHash)
	if err != nil {
		return "", hash, fmt.Errorf("caller secrets: %s: %w", name, err)
	}
	return ID(name), hash, nil
}

// Identify returns the caller a secret belongs to. Looking up the sha256 of
// a 32-byte random secret leaks nothing through timing: an attacker can't
// steer the hash toward a stored one.
func (r *Registry) Identify(secret string) (ID, bool) {
	id, ok := r.byHash[sha256.Sum256([]byte(secret))]
	return id, ok
}

// NewSecret makes a fresh caller secret and its hash, for
// HELM_CALLER_SECRETS or the callers page. The secret is shown once and
// never stored.
func NewSecret() (secret, hashHex string, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	secret = secretPrefix + base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(secret))
	return secret, hex.EncodeToString(sum[:]), nil
}

type contextKey struct{}

// WithID records the authenticated caller on a request context.
func WithID(ctx context.Context, id ID) context.Context {
	return context.WithValue(ctx, contextKey{}, id)
}

// FromContext returns the caller set by WithID.
func FromContext(ctx context.Context) (ID, bool) {
	id, ok := ctx.Value(contextKey{}).(ID)
	return id, ok
}
