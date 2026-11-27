package operator

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"strings"
)

// TokenPrefix marks a personal access token, so secret scanners (GitHub's
// among them) can catch a leaked one.
const TokenPrefix = "helm_pat_"

// lower base32 reads cleanly in a link or a terminal.
var secretEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// newSecret is 32 random bytes: cookies, invite links, token bodies.
func newSecret() string {
	b := make([]byte, 32)
	rand.Read(b)
	return strings.ToLower(secretEncoding.EncodeToString(b))
}

// newID is a public identifier: an account, session or token id.
func newID() string {
	b := make([]byte, 12)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// hashSecret is what's stored for a high-entropy secret. SHA-256 is
// enough here — there's nothing to brute-force in 256 random bits.
func hashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// recoveryCodeCount codes are made at 2FA setup, each usable once.
const recoveryCodeCount = 10

// newRecoveryCodes returns codes like "k3f9-x2mq-8hdv" and their hashes.
func newRecoveryCodes() (codes, hashes []string) {
	for range recoveryCodeCount {
		raw := newSecret()[:12]
		code := raw[0:4] + "-" + raw[4:8] + "-" + raw[8:12]
		codes = append(codes, code)
		hashes = append(hashes, hashSecret(normalizeRecovery(code)))
	}
	return codes, hashes
}

// normalizeRecovery accepts a code typed without dashes or in capitals.
func normalizeRecovery(code string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(code), "-", ""))
}
