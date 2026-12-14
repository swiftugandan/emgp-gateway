package jwks

import (
	"crypto"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
)

const maxKeys = 64

// Set is a kid-indexed map of public keys parsed from a JWKS document.
type Set struct {
	keys map[string]crypto.PublicKey
}

type jwksDoc struct {
	Keys []json.RawMessage `json:"keys"`
}

type jwk struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

// Parse decodes a JWKS document. Duplicate JSON keys and duplicate kids fail.
// Keys without kid, with the wrong use, or with an unsupported kty are skipped.
func Parse(b []byte) (*Set, error) {
	if len(b) == 0 {
		return nil, fail(KindMalformed, "jwks: empty document")
	}
	var doc jwksDoc
	if err := decodeUnique(b, &doc); err != nil {
		return nil, err
	}
	if doc.Keys == nil {
		return nil, fail(KindMalformed, "jwks: keys is missing")
	}
	if len(doc.Keys) > maxKeys {
		return nil, fail(KindMalformed, "jwks: too many keys")
	}
	set := &Set{keys: make(map[string]crypto.PublicKey, len(doc.Keys))}
	for _, raw := range doc.Keys {
		if err := rejectDuplicateKeys(raw); err != nil {
			return nil, err
		}
		var k jwk
		if err := decodeUnique(raw, &k); err != nil {
			return nil, err
		}
		if k.Kid == "" {
			continue
		}
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		pub, err := publicKey(k)
		if err != nil {
			continue
		}
		if _, dup := set.keys[k.Kid]; dup {
			return nil, fail(KindDuplicate, "jwks: duplicate kid")
		}
		set.keys[k.Kid] = pub
	}
	return set, nil
}

// Key returns the public key for kid. It never falls back to another key.
func (s *Set) Key(kid string) (crypto.PublicKey, bool) {
	if s == nil || kid == "" {
		return nil, false
	}
	k, ok := s.keys[kid]
	return k, ok
}

// Len is the number of usable keys.
func (s *Set) Len() int {
	if s == nil {
		return 0
	}
	return len(s.keys)
}

func publicKey(k jwk) (crypto.PublicKey, error) {
	switch k.Kty {
	case "RSA":
		if k.Alg != "" && k.Alg != "RS256" {
			return nil, fail(KindMalformed, "jwks: RSA alg is not RS256")
		}
		n, err := b64int(k.N)
		if err != nil || n.Sign() <= 0 {
			return nil, fail(KindMalformed, "jwks: invalid RSA modulus")
		}
		e, err := b64int(k.E)
		if err != nil || !e.IsInt64() {
			return nil, fail(KindMalformed, "jwks: invalid RSA exponent")
		}
		ei := int(e.Int64())
		if ei < 3 || ei%2 == 0 {
			return nil, fail(KindMalformed, "jwks: invalid RSA exponent")
		}
		pub := &rsa.PublicKey{N: n, E: ei}
		if pub.N.BitLen() < 2048 {
			return nil, fail(KindMalformed, "jwks: RSA key is too small")
		}
		return pub, nil
	case "EC":
		if k.Alg != "" && k.Alg != "ES256" {
			return nil, fail(KindMalformed, "jwks: EC alg is not ES256")
		}
		if k.Crv != "P-256" {
			return nil, fail(KindMalformed, "jwks: curve is not P-256")
		}
		x, err := b64int(k.X)
		if err != nil {
			return nil, fail(KindMalformed, "jwks: invalid EC X")
		}
		y, err := b64int(k.Y)
		if err != nil {
			return nil, fail(KindMalformed, "jwks: invalid EC Y")
		}
		if !p256OnCurve(x, y) {
			return nil, fail(KindMalformed, "jwks: EC point is not on P-256")
		}
		return &ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}, nil
	default:
		return nil, fail(KindMalformed, "jwks: unsupported kty")
	}
}

// p256OnCurve reports whether (x, y) is a valid uncompressed P-256 point.
// crypto/ecdh.NewPublicKey performs the on-curve check that elliptic.IsOnCurve used to.
func p256OnCurve(x, y *big.Int) bool {
	if x == nil || y == nil {
		return false
	}
	xb := x.Bytes()
	yb := y.Bytes()
	if len(xb) > 32 || len(yb) > 32 {
		return false
	}
	buf := make([]byte, 65)
	buf[0] = 0x04
	copy(buf[33-len(xb):33], xb)
	copy(buf[65-len(yb):65], yb)
	_, err := ecdh.P256().NewPublicKey(buf)
	return err == nil
}

func b64int(s string) (*big.Int, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) == 0 {
		return nil, fail(KindMalformed, "jwks: invalid base64url")
	}
	return new(big.Int).SetBytes(b), nil
}
