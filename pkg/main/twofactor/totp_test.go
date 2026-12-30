package twofactor

import (
	"encoding/base32"
	"strings"
	"testing"
	"time"
)

func TestCode(t *testing.T) {
	// RFC 6238 appendix B (SHA1), the last six of its eight digits.
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).
		EncodeToString([]byte("12345678901234567890"))
	cases := map[int64]string{
		59:         "287082",
		1111111109: "081804",
		1234567890: "005924",
		2000000000: "279037",
	}

	for unix, want := range cases {
		got, err := Code(secret, Step(time.Unix(unix, 0)))
		if err != nil || got != want {
			t.Errorf("Code at %d = %q, %v; want %q", unix, got, err, want)
		}
	}

	if _, err := Code("not base32!", 1); err == nil {
		t.Error("a broken secret gave a code")
	}
}

func TestVerify(t *testing.T) {
	secret := NewSecret()
	now := time.Unix(1_800_000_000, 0)

	prev, _ := Code(secret, Step(now)-1)
	cur, _ := Code(secret, Step(now))
	old, _ := Code(secret, Step(now)-3)

	step, ok := Verify(secret, prev, now, 0)
	if !ok || step != Step(now)-1 {
		t.Fatalf("previous step: %d %v", step, ok)
	}

	if _, ok := Verify(secret, prev, now, step); ok {
		t.Error("a used code worked again")
	}

	if _, ok := Verify(secret, cur[:3]+" "+cur[3:], now, step); !ok {
		t.Error("the current code with a space didn't work")
	}

	if _, ok := Verify(secret, old, now, 0); ok {
		t.Error("a code 90 seconds old worked")
	}

	if _, ok := Verify(secret, "12345", now, 0); ok {
		t.Error("a short code worked")
	}
}

func TestURI(t *testing.T) {
	u := URI("Go Media", "anna", "ABC")
	if !strings.HasPrefix(u, "otpauth://totp/Go%20Media:anna?") ||
		!strings.Contains(u, "secret=ABC") ||
		!strings.Contains(u, "issuer=Go+Media") {
		t.Errorf("URI = %s", u)
	}
}

func TestRecoveryCodes(t *testing.T) {
	codes, hashes := NewRecoveryCodes(10)
	if len(codes) != 10 || len(hashes) != 10 || len(codes[0]) != 14 {
		t.Fatalf("codes %v", codes)
	}

	rest, ok := UseRecoveryCode(hashes, strings.ToUpper(strings.ReplaceAll(codes[3], "-", " ")))
	if !ok || len(rest) != 9 {
		t.Fatalf("use: %v %d", ok, len(rest))
	}

	if _, ok := UseRecoveryCode(rest, codes[3]); ok {
		t.Error("a used recovery code worked again")
	}

	if _, ok := UseRecoveryCode(rest, "aaaa-bbbb-cccc"); ok {
		t.Error("an unknown code worked")
	}
}
