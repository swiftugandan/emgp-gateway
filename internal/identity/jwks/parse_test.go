package jwks_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"os"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/identity/jwks"
)

var (
	rsaKey *rsa.PrivateKey
	ecKey  *ecdsa.PrivateKey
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

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func rsaJWK(kid string) map[string]any {
	pub := &rsaKey.PublicKey
	return map[string]any{
		"kty": "RSA", "use": "sig", "alg": "RS256", "kid": kid,
		"n": b64(pub.N.Bytes()),
		"e": b64(big.NewInt(int64(pub.E)).Bytes()),
	}
}

func ecJWK(kid string) map[string]any {
	pub := &ecKey.PublicKey
	return map[string]any{
		"kty": "EC", "use": "sig", "alg": "ES256", "kid": kid, "crv": "P-256",
		"x": b64(pub.X.Bytes()),
		"y": b64(pub.Y.Bytes()),
	}
}

func marshalJWKS(t *testing.T, keys ...map[string]any) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{"keys": keys})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func kindOf(err error) jwks.Kind {
	e, ok := jwks.AsError(err)
	if !ok {
		return 0
	}
	return e.Kind
}

func TestParseRSAAndEC(t *testing.T) {
	set, err := jwks.Parse(marshalJWKS(t, rsaJWK("rsa1"), ecJWK("ec1")))
	if err != nil {
		t.Fatal(err)
	}
	if set.Len() != 2 {
		t.Fatalf("len %d", set.Len())
	}
	if _, ok := set.Key("rsa1"); !ok {
		t.Fatal("missing rsa1")
	}
	if _, ok := set.Key("ec1"); !ok {
		t.Fatal("missing ec1")
	}
	if _, ok := set.Key("nope"); ok {
		t.Fatal("fallback")
	}
}

func TestParseRejectsDuplicateKidAndJSONKey(t *testing.T) {
	_, err := jwks.Parse(marshalJWKS(t, rsaJWK("k1"), rsaJWK("k1")))
	if kindOf(err) != jwks.KindDuplicate {
		t.Fatalf("dup kid: %v", err)
	}
	_, err = jwks.Parse([]byte(`{"keys":[{"kty":"RSA","kid":"k","n":"AQ","e":"AQAB","n":"AQ"}]}`))
	if kindOf(err) != jwks.KindDuplicate {
		t.Fatalf("dup json: %v", err)
	}
}

func TestParseSkipsOctAndMissingKid(t *testing.T) {
	set, err := jwks.Parse(marshalJWKS(t,
		map[string]any{"kty": "oct", "kid": "sym", "k": "c2VjcmV0"},
		map[string]any{"kty": "RSA", "n": b64(rsaKey.N.Bytes()), "e": b64(big.NewInt(int64(rsaKey.E)).Bytes())},
		rsaJWK("ok"),
	))
	if err != nil {
		t.Fatal(err)
	}
	if set.Len() != 1 {
		t.Fatalf("len %d", set.Len())
	}
	if _, ok := set.Key("ok"); !ok {
		t.Fatal("missing ok")
	}
}

func TestParseSkipsOffCurveEC(t *testing.T) {
	off := map[string]any{
		"kty": "EC", "use": "sig", "alg": "ES256", "kid": "off", "crv": "P-256",
		"x": b64(big.NewInt(1).Bytes()),
		"y": b64(big.NewInt(1).Bytes()),
	}
	set, err := jwks.Parse(marshalJWKS(t, off, rsaJWK("ok")))
	if err != nil {
		t.Fatal(err)
	}
	if set.Len() != 1 {
		t.Fatalf("len %d", set.Len())
	}
	if _, ok := set.Key("off"); ok {
		t.Fatal("accepted off-curve point")
	}
}

func TestParseRejectsSmallRSA(t *testing.T) {
	n := new(big.Int).Lsh(big.NewInt(1), 1023)
	key := map[string]any{
		"kty": "RSA", "kid": "small",
		"n": b64(n.Bytes()),
		"e": b64(big.NewInt(65537).Bytes()),
	}
	set, err := jwks.Parse(marshalJWKS(t, key))
	if err != nil {
		t.Fatal(err)
	}
	if set.Len() != 0 {
		t.Fatal("accepted 1024-bit key")
	}
}
