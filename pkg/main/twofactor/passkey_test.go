package twofactor

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"errors"
	"testing"
)

const (
	testRP     = "media.example.org"
	testOrigin = "https://media.example.org:8443"
)

func testClientData(typ string, challenge []byte, origin string) []byte {
	b, _ := json.Marshal(
		clientData{Type: typ, Challenge: B64.EncodeToString(challenge), Origin: origin},
	)

	return b
}

// testAuthData is authenticator data for rp with flags and counter, and with
// credID as attested data when it isn't nil.
func testAuthData(rp string, flags byte, count uint32, credID []byte) []byte {
	h := sha256.Sum256([]byte(rp))
	out := append([]byte{}, h[:]...)
	out = append(out, flags)
	out = binary.BigEndian.AppendUint32(out, count)

	if credID != nil {
		out = append(out, make([]byte, 16)...)
		out = binary.BigEndian.AppendUint16(out, uint16(len(credID)))
		out = append(out, credID...)
		out = append(out, 0xa5) // the COSE key would follow
	}

	return out
}

type testSigner struct {
	alg  int
	pub  []byte
	sign func([]byte) []byte
}

func testSigners(t *testing.T) []testSigner {
	t.Helper()

	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ed, edPriv, _ := ed25519.GenerateKey(rand.Reader)
	rk, _ := rsa.GenerateKey(rand.Reader, 2048)

	der := func(k any) []byte {
		b, err := x509.MarshalPKIXPublicKey(k)
		if err != nil {
			t.Fatal(err)
		}

		return b
	}

	return []testSigner{
		{AlgES256, der(&ec.PublicKey), func(m []byte) []byte {
			h := sha256.Sum256(m)
			s, _ := ecdsa.SignASN1(rand.Reader, ec, h[:])

			return s
		}},
		{AlgEdDSA, der(ed), func(m []byte) []byte { return ed25519.Sign(edPriv, m) }},
		{AlgRS256, der(&rk.PublicKey), func(m []byte) []byte {
			h := sha256.Sum256(m)
			s, _ := rsa.SignPKCS1v15(rand.Reader, rk, crypto.SHA256, h[:])

			return s
		}},
		{AlgPS256, der(&rk.PublicKey), func(m []byte) []byte {
			h := sha256.Sum256(m)
			s, _ := rsa.SignPSS(rand.Reader, rk, crypto.SHA256, h[:], nil)

			return s
		}},
	}
}

func TestVerifyRegistration(t *testing.T) {
	ch := NewChallenge()
	id := []byte("credential-1")
	s := testSigners(t)[0]

	p, err := VerifyRegistration(
		testRP,
		testOrigin,
		ch,
		testClientData("webauthn.create", ch, testOrigin),
		testAuthData(testRP, flagUserPresent|flagAttestedData, 3, id),
		id,
		s.pub,
		s.alg,
	)
	if err != nil || p.SignCount != 3 || string(p.ID) != "credential-1" {
		t.Fatalf("registration: %+v %v", p, err)
	}

	bad := []struct {
		name              string
		cd, auth, id, pub []byte
		alg               int
		want              error
	}{
		{
			"other challenge",
			testClientData("webauthn.create", NewChallenge(), testOrigin),
			testAuthData(testRP, 0x41, 0, id),
			id,
			s.pub,
			s.alg,
			ErrPasskeyClientData,
		},
		{
			"other origin",
			testClientData("webauthn.create", ch, "https://evil.example"),
			testAuthData(testRP, 0x41, 0, id),
			id,
			s.pub,
			s.alg,
			ErrPasskeyClientData,
		},
		{
			"login data",
			testClientData("webauthn.get", ch, testOrigin),
			testAuthData(testRP, 0x41, 0, id),
			id,
			s.pub,
			s.alg,
			ErrPasskeyClientData,
		},
		{
			"other rp",
			testClientData("webauthn.create", ch, testOrigin),
			testAuthData("evil.example", 0x41, 0, id),
			id,
			s.pub,
			s.alg,
			ErrPasskeyAuthData,
		},
		{
			"no user",
			testClientData("webauthn.create", ch, testOrigin),
			testAuthData(testRP, 0x40, 0, id),
			id,
			s.pub,
			s.alg,
			ErrPasskeyAuthData,
		},
		{
			"other id",
			testClientData("webauthn.create", ch, testOrigin),
			testAuthData(testRP, 0x41, 0, id),
			[]byte("x"),
			s.pub,
			s.alg,
			ErrPasskeyAuthData,
		},
		{
			"wrong alg",
			testClientData("webauthn.create", ch, testOrigin),
			testAuthData(testRP, 0x41, 0, id),
			id,
			s.pub,
			AlgEdDSA,
			ErrPasskeyKey,
		},
		{
			"no key",
			testClientData("webauthn.create", ch, testOrigin),
			testAuthData(testRP, 0x41, 0, id),
			id,
			[]byte("junk"),
			s.alg,
			ErrPasskeyKey,
		},
	}
	for i := range bad {
		c := &bad[i]
		if _, err := VerifyRegistration(
			testRP,
			testOrigin,
			ch,
			c.cd,
			c.auth,
			c.id,
			c.pub,
			c.alg,
		); !errors.Is(
			err,
			c.want,
		) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
}

func TestVerifyLogin(t *testing.T) {
	signers := testSigners(t)
	for i := range signers {
		s := &signers[i]
		p := &Passkey{ID: []byte("id"), PublicKey: s.pub, Alg: s.alg, SignCount: 5}
		ch := NewChallenge()
		cd := testClientData("webauthn.get", ch, testOrigin)
		auth := testAuthData(testRP, flagUserPresent, 6, nil)
		h := sha256.Sum256(cd)
		sig := s.sign(append(append([]byte{}, auth...), h[:]...))

		if n, err := VerifyLogin(testRP, testOrigin, ch, p, cd, auth, sig); err != nil || n != 6 {
			t.Errorf("alg %d: %d %v", s.alg, n, err)
		}

		sig[len(sig)/2] ^= 0xff
		if _, err := VerifyLogin(
			testRP,
			testOrigin,
			ch,
			p,
			cd,
			auth,
			sig,
		); !errors.Is(
			err,
			ErrPasskeySignature,
		) {
			t.Errorf("alg %d with a broken signature: %v", s.alg, err)
		}
	}

	// The counter: a key that counts mustn't go back; synced keys stay 0.
	s := &signers[0]
	sign := func(count uint32) (cd, auth, sig []byte, ch []byte) {
		ch = NewChallenge()
		cd = testClientData("webauthn.get", ch, testOrigin)
		auth = testAuthData(testRP, flagUserPresent, count, nil)
		h := sha256.Sum256(cd)

		return cd, auth, s.sign(append(append([]byte{}, auth...), h[:]...)), ch
	}

	cd, auth, sig, ch := sign(5)
	if _, err := VerifyLogin(
		testRP,
		testOrigin,
		ch,
		&Passkey{PublicKey: s.pub, Alg: s.alg, SignCount: 5},
		cd,
		auth,
		sig,
	); !errors.Is(
		err,
		ErrPasskeyCounter,
	) {
		t.Errorf("same counter: %v", err)
	}

	cd, auth, sig, ch = sign(0)
	if _, err := VerifyLogin(
		testRP,
		testOrigin,
		ch,
		&Passkey{PublicKey: s.pub, Alg: s.alg},
		cd,
		auth,
		sig,
	); err != nil {
		t.Errorf("synced key with counter 0: %v", err)
	}

	if _, err := VerifyLogin(
		testRP,
		testOrigin,
		NewChallenge(),
		&Passkey{PublicKey: s.pub, Alg: s.alg},
		cd,
		auth,
		sig,
	); !errors.Is(
		err,
		ErrPasskeyClientData,
	) {
		t.Errorf("other challenge: %v", err)
	}
}
