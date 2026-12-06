package jwt

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"math/big"
	"strings"
)

// Verified is a Token whose signature has been checked against one key.
type Verified struct {
	Header  Header
	payload []byte
}

// Verify checks alg, typ, and the signature against key.
// It never tries a second key. allowedAlgs must include the header alg.
// HMAC algorithms and "none" are rejected even if they appear in allowedAlgs.
func (t *Token) Verify(key crypto.PublicKey, allowedAlgs []string, requireTyp string) (*Verified, error) {
	if t == nil {
		return nil, malformed("jwt: nil token")
	}
	if requireTyp == "" {
		requireTyp = "at+jwt"
	}
	if t.Header.Typ != requireTyp {
		return nil, fail(KindTyp, "jwt: typ is not an access token")
	}
	if !algAllowed(t.Header.Alg, allowedAlgs) {
		return nil, fail(KindAlg, "jwt: algorithm is not allowed")
	}
	switch t.Header.Alg {
	case "RS256":
		pub, ok := key.(*rsa.PublicKey)
		if !ok || pub == nil || pub.N == nil || pub.N.BitLen() < 2048 {
			return nil, fail(KindSignature, "jwt: key type does not match algorithm")
		}
		digest := sha256.Sum256([]byte(t.signed))
		if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest[:], t.sig); err != nil {
			return nil, fail(KindSignature, "jwt: signature is invalid")
		}
	case "ES256":
		pub, ok := key.(*ecdsa.PublicKey)
		if !ok || pub == nil || pub.Curve != elliptic.P256() {
			return nil, fail(KindSignature, "jwt: key type does not match algorithm")
		}
		if len(t.sig) != 64 {
			return nil, fail(KindSignature, "jwt: signature is invalid")
		}
		digest := sha256.Sum256([]byte(t.signed))
		r := new(big.Int).SetBytes(t.sig[:32])
		s := new(big.Int).SetBytes(t.sig[32:])
		if !ecdsa.Verify(pub, digest[:], r, s) {
			return nil, fail(KindSignature, "jwt: signature is invalid")
		}
	default:
		return nil, fail(KindAlg, "jwt: algorithm is not allowed")
	}
	return &Verified{Header: t.Header, payload: t.payload}, nil
}

func algAllowed(alg string, allowed []string) bool {
	if alg == "" {
		return false
	}
	lower := strings.ToLower(alg)
	if lower == "none" || strings.HasPrefix(lower, "hs") {
		return false
	}
	for _, a := range allowed {
		if a == alg {
			return true
		}
	}
	return false
}
