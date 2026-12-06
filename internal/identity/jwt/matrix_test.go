package jwt_test

import (
	"crypto/rsa"
	"strings"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/identity"
	"github.com/swiftugandan/emgp-gateway/internal/identity/jwt"
)

func TestHappyRS256AndES256(t *testing.T) {
	now := time.Now()
	claims := defaultClaims(now)

	tok := mustParse(t, signRS(t, "k1", "at+jwt", claims))
	v := mustVerifyRS(t, tok)
	p, err := v.Principal(check(now))
	if err != nil {
		t.Fatal(err)
	}
	if p.Subject != "user:emgp-alice" || p.Issuer != iss || p.Type != identity.PrincipalUser {
		t.Fatalf("%+v", p)
	}
	if !p.HasScopes("mcp:read") || p.AuthnMethod != "" {
		t.Fatalf("scopes %+v", p)
	}

	esTok, err := jwt.Parse(signES(t, "ec1", "at+jwt", claims))
	if err != nil {
		t.Fatal(err)
	}
	ev, err := esTok.Verify(&ecKey.PublicKey, []string{"RS256", "ES256"}, "at+jwt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ev.Principal(check(now)); err != nil {
		t.Fatal(err)
	}
}

func TestNegativeMatrix(t *testing.T) {
	now := time.Now()
	claims := defaultClaims(now)

	cases := []struct {
		name  string
		token string
		key   any
		algs  []string
		typ   string
		check jwt.Check
		stage string
		kind  jwt.Kind
	}{
		{
			name:  "alg none",
			token: signNone(t, claims),
			key:   &rsaKey.PublicKey,
			algs:  []string{"RS256", "ES256", "none"},
			typ:   "at+jwt",
			check: check(now),
			stage: "verify",
			kind:  jwt.KindAlg,
		},
		{
			name:  "HS256 key confusion using RSA modulus",
			token: signHS(t, rsaKey.N.Bytes(), claims),
			key:   &rsaKey.PublicKey,
			algs:  []string{"RS256", "ES256", "HS256"},
			typ:   "at+jwt",
			check: check(now),
			stage: "verify",
			kind:  jwt.KindAlg,
		},
		{
			name:  "wrong typ",
			token: signRS(t, "k1", "JWT", claims),
			key:   &rsaKey.PublicKey,
			algs:  []string{"RS256"},
			typ:   "at+jwt",
			check: check(now),
			stage: "verify",
			kind:  jwt.KindTyp,
		},
		{
			name:  "id-jag typ",
			token: signRS(t, "k1", "oauth-id-jag+jwt", claims),
			key:   &rsaKey.PublicKey,
			algs:  []string{"RS256"},
			typ:   "at+jwt",
			check: check(now),
			stage: "verify",
			kind:  jwt.KindTyp,
		},
		{
			name: "aud array without resource",
			token: signRS(t, "k1", "at+jwt", func() map[string]any {
				c := defaultClaims(now)
				c["aud"] = []string{"http://other.example/mcp"}
				return c
			}()),
			key:   &rsaKey.PublicKey,
			algs:  []string{"RS256"},
			typ:   "at+jwt",
			check: check(now),
			stage: "claims",
			kind:  jwt.KindAudience,
		},
		{
			name: "nbf in the future",
			token: signRS(t, "k1", "at+jwt", func() map[string]any {
				c := defaultClaims(now)
				c["nbf"] = now.Unix() + 3600
				return c
			}()),
			key:   &rsaKey.PublicKey,
			algs:  []string{"RS256"},
			typ:   "at+jwt",
			check: check(now),
			stage: "claims",
			kind:  jwt.KindNotYetValid,
		},
		{
			name: "expired",
			token: signRS(t, "k1", "at+jwt", func() map[string]any {
				c := defaultClaims(now)
				c["exp"] = now.Unix() - 120
				return c
			}()),
			key:   &rsaKey.PublicKey,
			algs:  []string{"RS256"},
			typ:   "at+jwt",
			check: jwt.Check{Issuers: []string{iss}, Audience: aud, Skew: 0, Now: now},
			stage: "claims",
			kind:  jwt.KindExpired,
		},
		{
			name: "missing sub",
			token: signRS(t, "k1", "at+jwt", func() map[string]any {
				c := defaultClaims(now)
				delete(c, "sub")
				return c
			}()),
			key:   &rsaKey.PublicKey,
			algs:  []string{"RS256"},
			typ:   "at+jwt",
			check: check(now),
			stage: "claims",
			kind:  jwt.KindSubject,
		},
		{
			name:  "oversized",
			token: strings.Repeat("a", jwt.MaxTokenBytes+1),
			stage: "parse",
			kind:  jwt.KindOversized,
		},
		{
			name:  "malformed base64",
			token: "aaa.!!!not-b64!!!.ccc",
			stage: "parse",
			kind:  jwt.KindMalformed,
		},
		{
			name:  "duplicate payload JSON keys",
			token: compactRaw(t, []byte(`{"alg":"RS256","typ":"at+jwt","kid":"k1"}`), []byte(`{"sub":"a","sub":"b","iss":"http://127.0.0.1:8092/as","aud":"http://127.0.0.1:8080/mcp","exp":9999999999,"iat":1}`), []byte("x")),
			stage: "parse",
			kind:  jwt.KindDuplicate,
		},
		{
			name:  "duplicate header alg",
			token: compactRaw(t, []byte(`{"alg":"RS256","alg":"none","typ":"at+jwt","kid":"k1"}`), []byte(`{"sub":"a"}`), []byte("x")),
			stage: "parse",
			kind:  jwt.KindDuplicate,
		},
		{
			name: "untrusted issuer",
			token: signRS(t, "k1", "at+jwt", func() map[string]any {
				c := defaultClaims(now)
				c["iss"] = iss + "/idp"
				return c
			}()),
			key:   &rsaKey.PublicKey,
			algs:  []string{"RS256"},
			typ:   "at+jwt",
			check: check(now),
			stage: "claims",
			kind:  jwt.KindIssuer,
		},
		{
			name: "tampered signature",
			token: func() string {
				s := signRS(t, "k1", "at+jwt", claims)
				parts := strings.Split(s, ".")
				sig := parts[2]
				first := byte('A')
				if sig[0] == 'A' {
					first = 'B'
				}
				parts[2] = string(first) + sig[1:]
				return strings.Join(parts, ".")
			}(),
			key:   &rsaKey.PublicKey,
			algs:  []string{"RS256"},
			typ:   "at+jwt",
			check: check(now),
			stage: "verify",
			kind:  jwt.KindSignature,
		},
		{
			name:  "four segments",
			token: "a.b.c.d",
			stage: "parse",
			kind:  jwt.KindMalformed,
		},
		{
			name: "missing iat",
			token: signRS(t, "k1", "at+jwt", func() map[string]any {
				c := defaultClaims(now)
				delete(c, "iat")
				return c
			}()),
			key:   &rsaKey.PublicKey,
			algs:  []string{"RS256"},
			typ:   "at+jwt",
			check: check(now),
			stage: "claims",
			kind:  jwt.KindIssuedAt,
		},
		{
			name:  "crit header",
			token: compactRaw(t, []byte(`{"alg":"RS256","typ":"at+jwt","kid":"k1","crit":["b64"]}`), []byte(`{"sub":"a"}`), []byte("x")),
			stage: "parse",
			kind:  jwt.KindCrit,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tok, err := jwt.Parse(tc.token)
			if tc.stage == "parse" {
				if kindOf(err) != tc.kind {
					t.Fatalf("parse kind=%v err=%v", kindOf(err), err)
				}
				return
			}
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			pub, _ := tc.key.(*rsa.PublicKey)
			v, err := tok.Verify(pub, tc.algs, tc.typ)
			if tc.stage == "verify" {
				if kindOf(err) != tc.kind {
					t.Fatalf("verify kind=%v err=%v", kindOf(err), err)
				}
				return
			}
			if err != nil {
				t.Fatalf("verify: %v", err)
			}
			_, err = v.Principal(tc.check)
			if kindOf(err) != tc.kind {
				t.Fatalf("claims kind=%v err=%v", kindOf(err), err)
			}
		})
	}
}

func TestUnverifiedIssuer(t *testing.T) {
	now := time.Now()
	tok := mustParse(t, signRS(t, "k1", "at+jwt", defaultClaims(now)))
	if tok.UnverifiedIssuer() != iss {
		t.Fatalf("iss %q", tok.UnverifiedIssuer())
	}
}

func TestClientPrincipalAndScopes(t *testing.T) {
	now := time.Now()
	c := defaultClaims(now)
	c["principal_type"] = "client"
	c["sub"] = "emgp-resource-server-client"
	c["scope"] = "mcp:read mcp:write mcp:read"
	c["authn_method"] = "enterprise-managed-authorization"
	tok := mustParse(t, signRS(t, "k1", "at+jwt", c))
	p, err := mustVerifyRS(t, tok).Principal(check(now))
	if err != nil {
		t.Fatal(err)
	}
	if p.Type != identity.PrincipalClient {
		t.Fatalf("type %s", p.Type)
	}
	if len(p.Scopes) != 2 || p.Scopes[0] != "mcp:read" || p.Scopes[1] != "mcp:write" {
		t.Fatalf("scopes %v", p.Scopes)
	}
	if p.AuthnMethod != "enterprise-managed-authorization" {
		t.Fatalf("method %s", p.AuthnMethod)
	}
}

func TestClockSkewAllowsBorderlineExp(t *testing.T) {
	now := time.Now()
	c := defaultClaims(now)
	c["exp"] = now.Unix() - 30
	tok := mustParse(t, signRS(t, "k1", "at+jwt", c))
	if _, err := mustVerifyRS(t, tok).Principal(check(now)); err != nil {
		t.Fatal(err)
	}
}

func TestWrongKeyTypeRejected(t *testing.T) {
	now := time.Now()
	tok := mustParse(t, signRS(t, "k1", "at+jwt", defaultClaims(now)))
	_, err := tok.Verify(&ecKey.PublicKey, []string{"RS256", "ES256"}, "at+jwt")
	if kindOf(err) != jwt.KindSignature {
		t.Fatalf("kind %v %v", kindOf(err), err)
	}
}

func TestExactAudienceString(t *testing.T) {
	now := time.Now()
	c := defaultClaims(now)
	c["aud"] = []any{aud, "https://other.example/"}
	tok := mustParse(t, signRS(t, "k1", "at+jwt", c))
	if _, err := mustVerifyRS(t, tok).Principal(check(now)); err != nil {
		t.Fatal(err)
	}
}
