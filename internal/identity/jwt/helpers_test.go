package jwt_test

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"os"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/identity/jwt"
)

var (
	rsaKey *rsa.PrivateKey
	ecKey  *ecdsa.PrivateKey
)

const (
	iss = "http://127.0.0.1:8092/as"
	aud = "http://127.0.0.1:8080/mcp"
)

func TestMain(m *testing.M) {
	var err error
	rsaKey, err = rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	ecKey, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func b64(b []byte) string {
	return base64.RawURLEncoding.EncodeToString(b)
}

func rsaJWK(kid string) map[string]any {
	pub := &rsaKey.PublicKey
	return map[string]any{
		"kty": "RSA", "use": "sig", "alg": "RS256", "kid": kid,
		"n": b64(pub.N.Bytes()),
		"e": b64(big.NewInt(int64(pub.E)).Bytes()),
	}
}

func defaultClaims(now time.Time) map[string]any {
	return map[string]any{
		"iss":            iss,
		"sub":            "user:emgp-alice",
		"aud":            aud,
		"exp":            now.Unix() + 600,
		"iat":            now.Unix(),
		"jti":            "emgp-test",
		"scope":          "mcp:read",
		"client_id":      "emgp-resource-server-client",
		"principal_type": "user",
	}
}

func signRS(t *testing.T, kid, typ string, claims map[string]any) string {
	t.Helper()
	hdr := map[string]any{"alg": "RS256", "typ": typ}
	if kid != "" {
		hdr["kid"] = kid
	}
	return signRSHeader(t, hdr, claims)
}

func signRSHeader(t *testing.T, hdr, claims map[string]any) string {
	t.Helper()
	return sign(t, hdr, claims, func(input []byte) []byte {
		digest := sha256.Sum256(input)
		sig, err := rsa.SignPKCS1v15(rand.Reader, rsaKey, crypto.SHA256, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		return sig
	})
}

func signES(t *testing.T, kid, typ string, claims map[string]any) string {
	t.Helper()
	return sign(t, map[string]any{"alg": "ES256", "typ": typ, "kid": kid}, claims, func(input []byte) []byte {
		digest := sha256.Sum256(input)
		r, s, err := ecdsa.Sign(rand.Reader, ecKey, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		out := make([]byte, 64)
		r.FillBytes(out[:32])
		s.FillBytes(out[32:])
		return out
	})
}

func signNone(t *testing.T, claims map[string]any) string {
	t.Helper()
	return sign(t, map[string]any{"alg": "none", "typ": "at+jwt", "kid": "k1"}, claims, func([]byte) []byte { return nil })
}

func signHS(t *testing.T, macKey []byte, claims map[string]any) string {
	t.Helper()
	return sign(t, map[string]any{"alg": "HS256", "typ": "at+jwt", "kid": "k1"}, claims, func(input []byte) []byte {
		m := hmac.New(sha256.New, macKey)
		m.Write(input)
		return m.Sum(nil)
	})
}

func sign(t *testing.T, hdr, claims map[string]any, signer func([]byte) []byte) string {
	t.Helper()
	hb, err := json.Marshal(hdr)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	input := b64(hb) + "." + b64(pb)
	return input + "." + b64(signer([]byte(input)))
}

func compactRaw(t *testing.T, hdrJSON, payloadJSON []byte, sig []byte) string {
	t.Helper()
	return b64(hdrJSON) + "." + b64(payloadJSON) + "." + b64(sig)
}

func mustParse(t *testing.T, compact string) *jwt.Token {
	t.Helper()
	tok, err := jwt.Parse(compact)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return tok
}

func mustVerifyRS(t *testing.T, tok *jwt.Token) *jwt.Verified {
	t.Helper()
	v, err := tok.Verify(&rsaKey.PublicKey, []string{"RS256", "ES256"}, "at+jwt")
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	return v
}

func kindOf(err error) jwt.Kind {
	e, ok := jwt.AsError(err)
	if !ok {
		return 0
	}
	return e.Kind
}

func check(now time.Time) jwt.Check {
	return jwt.Check{
		Issuers:  []string{iss},
		Audience: aud,
		Skew:     time.Minute,
		Now:      now,
	}
}
