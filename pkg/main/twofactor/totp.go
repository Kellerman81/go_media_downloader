// Package twofactor is the second login factor of the accounts: time-based
// one-time codes of an authenticator app (RFC 6238), one-time recovery
// codes, and the signature checks of passkeys (WebAuthn).
package twofactor

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" // RFC 6238 codes are HMAC-SHA1; every authenticator app expects it.
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Period is the life of a code; Digits its length.
const (
	Period = 30
	Digits = 6
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewSecret is a random shared secret (160 bits, base32) for an
// authenticator app.
func NewSecret() string {
	b := make([]byte, 20)

	_, _ = rand.Read(b)

	return b32.EncodeToString(b)
}

// Step is the time step of t.
func Step(t time.Time) int64 { return t.Unix() / Period }

// Code is the code of secret for a time step.
func Code(secret string, step int64) (string, error) {
	key, err := b32.DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		return "", err
	}

	var msg [8]byte

	binary.BigEndian.PutUint64(msg[:], uint64(step))

	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])

	sum := mac.Sum(nil)

	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff

	s := strconv.FormatUint(uint64(n%1_000_000), 10)

	return logger.JoinStrings(strings.Repeat("0", Digits-len(s)), s), nil
}

// Verify checks code against secret at now, allowing one step of clock
// drift either way. A step at or before last (the one used last) is
// refused, so a code can't be used twice. It returns the step to store.
func Verify(secret, code string, now time.Time, last int64) (int64, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != Digits {
		return 0, false
	}

	cur := Step(now)
	for step := cur - 1; step <= cur+1; step++ {
		if step <= last {
			continue
		}

		want, err := Code(secret, step)
		if err == nil && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return step, true
		}
	}

	return 0, false
}

// URI is the otpauth address an authenticator app reads from the QR code.
func URI(issuer, account, secret string) string {
	v := url.Values{}
	v.Set("secret", secret)
	v.Set("issuer", issuer)
	v.Set("period", strconv.Itoa(Period))
	v.Set("digits", strconv.Itoa(Digits))

	return logger.JoinStrings(
		"otpauth://totp/",
		url.PathEscape(logger.JoinStrings(issuer, ":", account)),
		"?",
		v.Encode(),
	)
}

// NewRecoveryCodes are n one-time codes ("abcd-efgh-ijkl") and their
// hashes, which are what is stored.
func NewRecoveryCodes(n int) (codes, hashes []string) {
	enc := base32.NewEncoding("abcdefghijkmnpqrstuvwxyz23456789").WithPadding(base32.NoPadding)

	for range n {
		b := make([]byte, 8)

		_, _ = rand.Read(b)

		s := enc.EncodeToString(b)[:12]
		code := logger.JoinStrings(s[:4], "-", s[4:8], "-", s[8:])

		codes = append(codes, code)
		hashes = append(hashes, HashRecoveryCode(code))
	}

	return codes, hashes
}

// HashRecoveryCode is the stored form of a recovery code; case, spaces and
// dashes don't matter.
func HashRecoveryCode(code string) string {
	c := strings.ToLower(code)

	c = strings.NewReplacer("-", "", " ", "").Replace(c)

	sum := sha256.Sum256([]byte(c))

	return hex.EncodeToString(sum[:])
}

// UseRecoveryCode looks code up in hashes: the hashes without it and true
// when it is one of them.
func UseRecoveryCode(hashes []string, code string) ([]string, bool) {
	h := HashRecoveryCode(code)
	for i := range hashes {
		if subtle.ConstantTimeCompare([]byte(hashes[i]), []byte(h)) != 1 {
			continue
		}

		rest := make([]string, 0, len(hashes)-1)

		rest = append(rest, hashes[:i]...)

		return append(rest, hashes[i+1:]...), true
	}

	return hashes, false
}
