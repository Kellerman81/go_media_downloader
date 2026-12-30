package twofactor

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash"
)

// COSE algorithms of the passkeys this checks.
const (
	AlgES256 = -7
	AlgEdDSA = -8
	AlgPS256 = -37
	AlgRS256 = -257
)

// The flags of the authenticator data.
const (
	flagUserPresent  = 0x01
	flagAttestedData = 0x40
)

// Errors of the passkey checks.
var (
	ErrPasskeyClientData = errors.New("passkey: client data doesn't match")
	ErrPasskeyAuthData   = errors.New("passkey: authenticator data doesn't match")
	ErrPasskeySignature  = errors.New("passkey: signature doesn't match")
	ErrPasskeyKey        = errors.New("passkey: unsupported key")
	ErrPasskeyCounter    = errors.New("passkey: signature counter went back (a cloned key?)")
)

// B64 is the base64url form WebAuthn uses for ids and challenges.
var B64 = base64.RawURLEncoding

// NewChallenge is a random challenge for one registration or login.
func NewChallenge() []byte {
	b := make([]byte, 32)

	_, _ = rand.Read(b)

	return b
}

// Passkey is a registered passkey: its credential id, public key (DER,
// SubjectPublicKeyInfo as the browser's getPublicKey() returns it), COSE
// algorithm and last signature counter.
type Passkey struct {
	ID        []byte
	PublicKey []byte
	Alg       int
	SignCount uint32
}

type clientData struct {
	Type      string `json:"type"`
	Challenge string `json:"challenge"`
	Origin    string `json:"origin"`
}

// checkClientData checks the browser's client data: the ceremony, the
// challenge the server sent and the page's origin.
func checkClientData(raw []byte, typ string, challenge []byte, origin string) error {
	var cd clientData

	if err := json.Unmarshal(raw, &cd); err != nil {
		return ErrPasskeyClientData
	}

	got, err := B64.DecodeString(cd.Challenge)
	if err != nil || cd.Type != typ || cd.Origin != origin || !bytes.Equal(got, challenge) {
		return ErrPasskeyClientData
	}

	return nil
}

// checkAuthData checks the relying party and the user's presence and
// returns the flags and the signature counter.
func checkAuthData(auth []byte, rpID string) (byte, uint32, error) {
	if len(auth) < 37 {
		return 0, 0, ErrPasskeyAuthData
	}

	rp := sha256.Sum256([]byte(rpID))
	if !bytes.Equal(auth[:32], rp[:]) || auth[32]&flagUserPresent == 0 {
		return 0, 0, ErrPasskeyAuthData
	}

	return auth[32], binary.BigEndian.Uint32(auth[33:37]), nil
}

// VerifyRegistration checks a new passkey: the client data
// (webauthn.create), the authenticator data (getAuthenticatorData()), that
// it names the credential id, and that the key (getPublicKey()) is one
// this can check. The attestation isn't checked: the account adds a key
// for itself, and "none" is what the page asks for.
func VerifyRegistration(
	rpID, origin string,
	challenge, clientDataJSON, authData, credID, publicKey []byte,
	alg int,
) (*Passkey, error) {
	if err := checkClientData(clientDataJSON, "webauthn.create", challenge, origin); err != nil {
		return nil, err
	}

	flags, count, err := checkAuthData(authData, rpID)
	if err != nil {
		return nil, err
	}

	// After the counter: the AAGUID (16), the id's length (2) and the id.
	if flags&flagAttestedData == 0 || len(authData) < 55 {
		return nil, ErrPasskeyAuthData
	}

	n := int(binary.BigEndian.Uint16(authData[53:55]))
	if len(credID) == 0 || len(authData) < 55+n || !bytes.Equal(authData[55:55+n], credID) {
		return nil, ErrPasskeyAuthData
	}

	if _, err := parseKey(publicKey, alg); err != nil {
		return nil, err
	}

	return &Passkey{ID: credID, PublicKey: publicKey, Alg: alg, SignCount: count}, nil
}

// VerifyLogin checks a login with passkey p: client data (webauthn.get),
// authenticator data and the signature over both. It returns the new
// signature counter to store.
func VerifyLogin(
	rpID, origin string,
	challenge []byte,
	p *Passkey,
	clientDataJSON, authData, signature []byte,
) (uint32, error) {
	if err := checkClientData(clientDataJSON, "webauthn.get", challenge, origin); err != nil {
		return 0, err
	}

	_, count, err := checkAuthData(authData, rpID)
	if err != nil {
		return 0, err
	}

	key, err := parseKey(p.PublicKey, p.Alg)
	if err != nil {
		return 0, err
	}

	cdHash := sha256.Sum256(clientDataJSON)
	signed := make([]byte, 0, len(authData)+len(cdHash))

	signed = append(signed, authData...)
	signed = append(signed, cdHash[:]...)

	if !verifySignature(key, p.Alg, signed, signature) {
		return 0, ErrPasskeySignature
	}

	// Synced passkeys always say 0; a key that counts must count up.
	if (count != 0 || p.SignCount != 0) && count <= p.SignCount {
		return 0, ErrPasskeyCounter
	}

	return count, nil
}

func parseKey(der []byte, alg int) (crypto.PublicKey, error) {
	key, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, ErrPasskeyKey
	}

	switch k := key.(type) {
	case *ecdsa.PublicKey:
		if alg != AlgES256 {
			return nil, ErrPasskeyKey
		}

		return k, nil

	case *rsa.PublicKey:
		if alg != AlgRS256 && alg != AlgPS256 {
			return nil, ErrPasskeyKey
		}

		return k, nil

	case ed25519.PublicKey:
		if alg != AlgEdDSA {
			return nil, ErrPasskeyKey
		}

		return k, nil
	}

	return nil, ErrPasskeyKey
}

func verifySignature(key crypto.PublicKey, alg int, signed, sig []byte) bool {
	switch k := key.(type) {
	case *ecdsa.PublicKey:
		var h hash.Hash

		switch k.Curve {
		case elliptic.P384():
			h = sha512.New384()
		case elliptic.P521():
			h = sha512.New()
		default:
			h = sha256.New()
		}

		h.Write(signed)

		return ecdsa.VerifyASN1(k, h.Sum(nil), sig)

	case *rsa.PublicKey:
		sum := sha256.Sum256(signed)
		if alg == AlgPS256 {
			return rsa.VerifyPSS(k, crypto.SHA256, sum[:], sig, nil) == nil
		}

		return rsa.VerifyPKCS1v15(k, crypto.SHA256, sum[:], sig) == nil

	case ed25519.PublicKey:
		return ed25519.Verify(k, signed, sig)
	}

	return false
}
