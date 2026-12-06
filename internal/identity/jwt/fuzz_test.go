package jwt_test

import (
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/identity/jwt"
)

func FuzzParseJWT(f *testing.F) {
	f.Add("eyJhbGciOiJub25lIiwidHlwIjoiYXQrand0In0.eyJzdWIiOiJhIn0.")
	f.Add("")
	f.Add("a.b.c")
	f.Add("a.b")
	f.Add("a.b.c.d")
	f.Add(strings.Repeat("a", 9000))
	f.Add("aaa.!!!not-b64!!!.ccc")
	f.Fuzz(func(t *testing.T, s string) {
		tok, err := jwt.Parse(s)
		if err != nil {
			if tok != nil {
				t.Fatal("token returned with error")
			}
			return
		}
		if tok == nil {
			t.Fatal("nil token without error")
		}
		_ = tok.Header.Alg
		_ = tok.UnverifiedIssuer()
	})
}
