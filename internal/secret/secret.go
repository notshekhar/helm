// Package secret is envelope encryption for the provider keys helm stores
// (docs/helm/operators.md#provider-keys-stored-in-helm). Each value gets
// its own random data key; data keys are wrapped by the key-encryption
// key (KEK), which lives only in helm's environment, never in Postgres —
// so a dump or a replica of the database reveals nothing.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// KeySize is AES-256's, for the KEK and every data key.
const KeySize = 32

// sealedVersion prefixes every sealed value, so the format can change.
const sealedVersion = "v1"

var (
	ErrNoKEK      = errors.New("no key-encryption key (HELM_KEK) is set")
	ErrUnknownKEK = errors.New("sealed by a key-encryption key helm doesn't have")
	ErrCorrupt    = errors.New("sealed value is corrupt or was moved to another row")
)

// Keyring holds the KEK in use and, during a rotation, the next one.
// Values sealed by either open; new values are sealed by next when it's
// set, so a rotation never leaves a value behind.
type Keyring struct {
	current, next *kek
}

type kek struct {
	id  string // names the KEK inside a sealed value without revealing it
	key []byte
}

func newKEK(key []byte) (*kek, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("a key-encryption key must be %d bytes, got %d", KeySize, len(key))
	}
	sum := sha256.Sum256(key)
	return &kek{id: hex.EncodeToString(sum[:4]), key: key}, nil
}

// NewKeyring takes the current KEK and an optional next one (nil).
func NewKeyring(current, next []byte) (*Keyring, error) {
	k := &Keyring{}
	var err error
	if k.current, err = newKEK(current); err != nil {
		return nil, err
	}
	if next != nil {
		if k.next, err = newKEK(next); err != nil {
			return nil, fmt.Errorf("next: %w", err)
		}
	}
	return k, nil
}

// Rotating reports whether a next KEK is set.
func (k *Keyring) Rotating() bool { return k.next != nil }

// sealer is the KEK new values are sealed with.
func (k *Keyring) sealer() *kek {
	if k.next != nil {
		return k.next
	}
	return k.current
}

func (k *Keyring) byID(id string) (*kek, error) {
	for _, c := range []*kek{k.current, k.next} {
		if c != nil && c.id == id {
			return c, nil
		}
	}
	return nil, ErrUnknownKEK
}

// Seal encrypts plaintext. aad binds the result to where it's stored (the
// upstream id): a value copied onto another row won't open.
func (k *Keyring) Seal(plaintext []byte, aad string) (string, error) {
	dataKey := make([]byte, KeySize)
	rand.Read(dataKey)
	body, err := encrypt(dataKey, plaintext, aad)
	if err != nil {
		return "", err
	}
	return k.wrap(k.sealer(), dataKey, body)
}

// Open decrypts a value Seal made.
func (k *Keyring) Open(sealed, aad string) ([]byte, error) {
	dataKey, body, err := k.unwrap(sealed)
	if err != nil {
		return nil, err
	}
	return decrypt(dataKey, body, aad)
}

// Rewrap moves a value onto the sealing KEK without touching the data it
// protects: rotation re-wraps data keys, nobody re-enters provider keys.
func (k *Keyring) Rewrap(sealed string) (string, error) {
	dataKey, body, err := k.unwrap(sealed)
	if err != nil {
		return "", err
	}
	return k.wrap(k.sealer(), dataKey, body)
}

// SealedBy reports which KEK id sealed a value, for rotation progress.
func SealedBy(sealed string) string {
	parts := strings.Split(sealed, ":")
	if len(parts) != 4 {
		return ""
	}
	return parts[1]
}

// wrap renders "v1:<kek id>:<wrapped data key>:<encrypted value>".
func (k *Keyring) wrap(by *kek, dataKey, body []byte) (string, error) {
	wrapped, err := encrypt(by.key, dataKey, by.id)
	if err != nil {
		return "", err
	}
	b64 := base64.RawStdEncoding.EncodeToString
	return strings.Join([]string{sealedVersion, by.id, b64(wrapped), b64(body)}, ":"), nil
}

func (k *Keyring) unwrap(sealed string) (dataKey, body []byte, err error) {
	parts := strings.Split(sealed, ":")
	if len(parts) != 4 || parts[0] != sealedVersion {
		return nil, nil, ErrCorrupt
	}
	by, err := k.byID(parts[1])
	if err != nil {
		return nil, nil, err
	}
	wrapped, err1 := base64.RawStdEncoding.DecodeString(parts[2])
	body, err2 := base64.RawStdEncoding.DecodeString(parts[3])
	if err1 != nil || err2 != nil {
		return nil, nil, ErrCorrupt
	}
	if dataKey, err = decrypt(by.key, wrapped, by.id); err != nil {
		return nil, nil, err
	}
	return dataKey, body, nil
}

// encrypt is AES-256-GCM with a random nonce, returned as nonce‖ciphertext.
func encrypt(key, plaintext []byte, aad string) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	rand.Read(nonce)
	return gcm.Seal(nonce, nonce, plaintext, []byte(aad)), nil
}

func decrypt(key, data []byte, aad string) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	if len(data) < gcm.NonceSize() {
		return nil, ErrCorrupt
	}
	out, err := gcm.Open(nil, data[:gcm.NonceSize()], data[gcm.NonceSize():], []byte(aad))
	if err != nil {
		return nil, ErrCorrupt
	}
	return out, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
