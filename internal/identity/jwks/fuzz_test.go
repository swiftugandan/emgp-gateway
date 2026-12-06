package jwks_test

import (
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/identity/jwks"
)

func FuzzParseJWKS(f *testing.F) {
	f.Add([]byte(`{"keys":[]}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(``))
	f.Add([]byte(`{"keys":[{"kty":"RSA","kid":"k","n":"AQ","e":"AQAB"}]}`))
	f.Add([]byte(`{"keys":[{"kty":"oct","k":"YQ"}]}`))
	f.Add([]byte(`{"keys":{"kty":"RSA"}}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		set, err := jwks.Parse(b)
		if err != nil {
			if set != nil {
				t.Fatal("set returned with error")
			}
			return
		}
		if set == nil {
			t.Fatal("nil set without error")
		}
		_, _ = set.Key("k")
		_ = set.Len()
	})
}
