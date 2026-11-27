package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/notshekhar/helm/internal/adapter"
	"github.com/notshekhar/helm/internal/secret"
	"github.com/notshekhar/helm/internal/storage"
	"github.com/notshekhar/helm/internal/upstream"
)

// providerKeys are the stored provider keys, decrypted into memory, and
// the keyring (HELM_KEK) that opens them. Without a KEK, helm runs on
// env: keys alone.
type providerKeys struct {
	db     storage.Store
	ring   *secret.Keyring // nil: no HELM_KEK
	stored *adapter.StoredKeys
}

func openProviderKeys(ctx context.Context, db storage.Store, logger *slog.Logger) (*providerKeys, error) {
	k := &providerKeys{db: db, stored: adapter.NewStoredKeys()}
	ring, err := secret.LoadKeyring(os.Getenv)
	switch {
	case errors.Is(err, secret.ErrNoKEK):
		logger.Info("no HELM_KEK: provider keys can't be stored, env: references only")
		return k, nil
	case err != nil:
		return nil, err
	}
	k.ring = ring
	if err := k.refresh(ctx); err != nil {
		return nil, err
	}
	logger.Info("stored keys loaded", "rotating", ring.Rotating())
	return k, nil
}

// ensureKEK is the path of the key-encryption key `helm start` keeps in
// home, made on first use. Back it up: the stored provider keys can't be
// opened without it.
func ensureKEK(home string) (string, error) {
	path := filepath.Join(home, "kek")
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(hex.EncodeToString(key)+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("writing the key-encryption key: %w", err)
	}
	return path, nil
}

// refresh decrypts every stored key again, so a key another instance
// stored reaches this one on the next reload.
func (k *providerKeys) refresh(ctx context.Context) error {
	if k.ring == nil {
		return nil
	}
	sealed, err := k.db.SealedCredentials(ctx)
	if err != nil {
		return err
	}
	for _, s := range sealed {
		key, err := k.ring.Open(s.Value, storage.CredentialAAD(s.UpstreamID))
		if err != nil {
			return fmt.Errorf("stored key for %s: %w", s.UpstreamID, err)
		}
		k.stored.Set(s.UpstreamID, string(key))
	}
	return nil
}

// ready says why an upstream can't be called, naming the missing KEK when
// that's the cause.
func (k *providerKeys) ready(models *adapter.Factory) func(upstream.Upstream) error {
	return func(up upstream.Upstream) error {
		if k.ring == nil && strings.HasPrefix(up.Credential, "stored:") {
			return fmt.Errorf("upstream %s uses a stored key, but HELM_KEK is not set", up.ID)
		}
		return models.Ready(up)
	}
}

// resolver turns credential references into keys: env: from the
// environment, stored: from the decrypted keys.
func (k *providerKeys) resolver() adapter.Chain {
	return adapter.Chain{Env: os.Getenv, Stored: k.stored}
}
