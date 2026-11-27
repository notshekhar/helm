package operator

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"time"
)

// TOTP is RFC 6238 as every authenticator app speaks it: SHA-1, 6
// digits, 30-second steps.
const (
	totpStep   = 30 * time.Second
	totpDigits = 6
	// totpSkew accepts the step before and after, for clocks a little off.
	totpSkew = 1
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewTOTPSecret is 20 random bytes in base32, as authenticator apps take it.
func NewTOTPSecret() string {
	raw := make([]byte, 20)
	rand.Read(raw)
	return b32.EncodeToString(raw)
}

// TOTPURL is the otpauth:// link a QR code carries.
func TOTPURL(secret, email string) string {
	label := url.PathEscape("helm:" + email)
	return fmt.Sprintf("otpauth://totp/%s?secret=%s&issuer=helm&digits=%d&period=%d",
		label, secret, totpDigits, int(totpStep.Seconds()))
}

// totpStepAt is the step number at t.
func totpStepAt(t time.Time) int64 { return t.Unix() / int64(totpStep.Seconds()) }

// TOTPCode is the code for one step.
func TOTPCode(secret string, step int64) (string, error) {
	key, err := b32.DecodeString(secret)
	if err != nil {
		return "", fmt.Errorf("totp secret: %w", err)
	}
	mac := hmac.New(sha1.New, key)
	binary.Write(mac, binary.BigEndian, step)
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, n%1_000_000), nil
}

// checkTOTP finds the step code matches near now. A step at or before
// lastUsed is refused, so a code seen over a shoulder can't be replayed.
func checkTOTP(secret, code string, now time.Time, lastUsed int64) (step int64, ok bool) {
	current := totpStepAt(now)
	for s := current - totpSkew; s <= current+totpSkew; s++ {
		want, err := TOTPCode(secret, s)
		if err == nil && s > lastUsed && hmac.Equal([]byte(want), []byte(code)) {
			return s, true
		}
	}
	return 0, false
}
