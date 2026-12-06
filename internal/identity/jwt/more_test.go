package jwt_test

import (
	"crypto/rsa"
	"encoding/json"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/identity/jwt"
)

func TestParseEdgeCases(t *testing.T) {
	cases := []struct {
		in   string
		kind jwt.Kind
	}{
		{"", jwt.KindMalformed},
		{"   a.b.c", jwt.KindMalformed},
		{".b.c", jwt.KindMalformed},
		{"a..c", jwt.KindMalformed},
		{"a.b.", jwt.KindMalformed},
		{compactRaw(t, []byte(`[]`), []byte(`{"sub":"a"}`), []byte("x")), jwt.KindMalformed},
		{compactRaw(t, []byte(`{"alg":"RS256"}`), []byte(`[]`), []byte("x")), jwt.KindMalformed},
		{compactRaw(t, []byte(`{"alg":"RS256"}`), []byte(`{"sub":"a"} extra`), []byte("x")), jwt.KindMalformed},
		{compactRaw(t, []byte(`{"alg":"RS256","typ":"at+jwt","kid":"k","crit":"alg"}`), []byte(`{"sub":"a"}`), []byte("x")), jwt.KindMalformed},
	}
	for _, tc := range cases {
		_, err := jwt.Parse(tc.in)
		if kindOf(err) != tc.kind {
			t.Fatalf("%q kind=%v err=%v", tc.in, kindOf(err), err)
		}
	}

	ok := compactRaw(t, []byte(`{"alg":"RS256","typ":"at+jwt","kid":"k","crit":[]}`), []byte(`{"sub":"a","iss":"i"}`), []byte("x"))
	tok, err := jwt.Parse(ok)
	if err != nil {
		t.Fatal(err)
	}
	if tok.UnverifiedIssuer() != "i" {
		t.Fatal(tok.UnverifiedIssuer())
	}
	if (*jwt.Token)(nil).UnverifiedIssuer() != "" {
		t.Fatal("nil issuer")
	}
}

func TestVerifyAndClaimsEdges(t *testing.T) {
	now := time.Now()
	if _, err := (*jwt.Token)(nil).Verify(&rsaKey.PublicKey, []string{"RS256"}, ""); kindOf(err) != jwt.KindMalformed {
		t.Fatalf("nil token %v", err)
	}
	if _, err := (*jwt.Verified)(nil).Principal(check(now)); kindOf(err) != jwt.KindUnverified {
		t.Fatalf("nil verified %v", err)
	}

	small := &rsa.PublicKey{N: new(big.Int).Lsh(big.NewInt(1), 1023), E: 65537}
	tok := mustParse(t, signRS(t, "k1", "at+jwt", defaultClaims(now)))
	if _, err := tok.Verify(small, []string{"RS256"}, "at+jwt"); kindOf(err) != jwt.KindSignature {
		t.Fatalf("small rsa %v", err)
	}

	esTok := mustParse(t, signES(t, "ec", "at+jwt", defaultClaims(now)))
	parts := strings.Split(signES(t, "ec", "at+jwt", defaultClaims(now)), ".")
	short := parts[0] + "." + parts[1] + "." + b64([]byte("short"))
	st, err := jwt.Parse(short)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Verify(&ecKey.PublicKey, []string{"ES256"}, ""); kindOf(err) != jwt.KindSignature {
		t.Fatalf("short es %v", err)
	}
	_ = esTok

	c := defaultClaims(now)
	c["exp"] = "soon"
	tok = mustParse(t, signRS(t, "k1", "at+jwt", c))
	if _, err := mustVerifyRS(t, tok).Principal(check(now)); kindOf(err) != jwt.KindExpired {
		t.Fatalf("bad exp %v", err)
	}

	c = defaultClaims(now)
	c["nbf"] = "later"
	tok = mustParse(t, signRS(t, "k1", "at+jwt", c))
	if _, err := mustVerifyRS(t, tok).Principal(check(now)); kindOf(err) != jwt.KindNotYetValid {
		t.Fatalf("bad nbf %v", err)
	}

	c = defaultClaims(now)
	c["iat"] = now.Unix() + 3600
	tok = mustParse(t, signRS(t, "k1", "at+jwt", c))
	if _, err := mustVerifyRS(t, tok).Principal(check(now)); kindOf(err) != jwt.KindIssuedAt {
		t.Fatalf("future iat %v", err)
	}

	c = defaultClaims(now)
	c["principal_type"] = ""
	tok = mustParse(t, signRS(t, "k1", "at+jwt", c))
	p, err := mustVerifyRS(t, tok).Principal(check(now))
	if err != nil || p.Type != "user" {
		t.Fatalf("empty type %v %+v", err, p)
	}

	c = defaultClaims(now)
	c["principal_type"] = "robot"
	tok = mustParse(t, signRS(t, "k1", "at+jwt", c))
	if _, err := mustVerifyRS(t, tok).Principal(check(now)); kindOf(err) != jwt.KindMalformed {
		t.Fatalf("bad type %v", err)
	}

	c = defaultClaims(now)
	c["aud"] = ""
	tok = mustParse(t, signRS(t, "k1", "at+jwt", c))
	if _, err := mustVerifyRS(t, tok).Principal(check(now)); kindOf(err) != jwt.KindAudience {
		t.Fatalf("empty aud %v", err)
	}

	c = defaultClaims(now)
	c["aud"] = []any{1}
	tok = mustParse(t, signRS(t, "k1", "at+jwt", c))
	if _, err := mustVerifyRS(t, tok).Principal(check(now)); kindOf(err) != jwt.KindAudience {
		t.Fatalf("aud nums %v", err)
	}

	c = defaultClaims(now)
	delete(c, "scope")
	c["principal_type"] = json.Number("1")
	tok = mustParse(t, signRS(t, "k1", "at+jwt", c))
	if _, err := mustVerifyRS(t, tok).Principal(check(now)); kindOf(err) != jwt.KindMalformed {
		t.Fatalf("numeric principal %v", err)
	}

	chk := check(now)
	chk.Audience = ""
	tok = mustParse(t, signRS(t, "k1", "at+jwt", defaultClaims(now)))
	if _, err := mustVerifyRS(t, tok).Principal(chk); kindOf(err) != jwt.KindAudience {
		t.Fatalf("empty resource %v", err)
	}

	chk = check(now)
	chk.Skew = -time.Second
	chk.Now = time.Time{}
	if _, err := mustVerifyRS(t, tok).Principal(chk); err != nil {
		t.Fatal(err)
	}
}

func TestErrorHelpers(t *testing.T) {
	if (*jwt.Error)(nil).Error() != "" {
		t.Fatal("nil error")
	}
	if _, ok := jwt.AsError(nil); ok {
		t.Fatal("as nil")
	}
	_, err := jwt.Parse("nope")
	if _, ok := jwt.AsError(err); !ok {
		t.Fatal("as parse")
	}
	if err.Error() == "" {
		t.Fatal("empty message")
	}
}

func TestNestedDuplicateJSON(t *testing.T) {
	payload := []byte(`{"iss":"i","sub":"s","aud":"a","exp":1,"iat":1,"nested":{"x":1,"x":2}}`)
	tok := compactRaw(t, []byte(`{"alg":"RS256","typ":"at+jwt"}`), payload, []byte("x"))
	_, err := jwt.Parse(tok)
	if kindOf(err) != jwt.KindDuplicate {
		t.Fatalf("%v", err)
	}
}

func TestAlgEmptyRejected(t *testing.T) {
	now := time.Now()
	raw := compactRaw(t, []byte(`{"typ":"at+jwt","kid":"k"}`), mustJSON(t, defaultClaims(now)), []byte("x"))
	tok, err := jwt.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	_, err = tok.Verify(&rsaKey.PublicKey, []string{"RS256"}, "at+jwt")
	if kindOf(err) != jwt.KindAlg {
		t.Fatalf("%v", err)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
