package jwks_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/identity/jwks"
)

func TestParseEdges(t *testing.T) {
	if _, err := jwks.Parse(nil); kindOf(err) != jwks.KindMalformed {
		t.Fatalf("%v", err)
	}
	if _, err := jwks.Parse([]byte(`{"kty":"RSA"}`)); kindOf(err) != jwks.KindMalformed {
		t.Fatalf("missing keys %v", err)
	}
	if _, err := jwks.Parse([]byte(`{"keys":[]} extra`)); err == nil {
		t.Fatal("trailing")
	}
	keys := make([]map[string]any, 65)
	for i := range keys {
		keys[i] = rsaJWK("k")
	}
	b, _ := json.Marshal(map[string]any{"keys": keys})
	if _, err := jwks.Parse(b); kindOf(err) != jwks.KindMalformed {
		t.Fatalf("too many %v", err)
	}
	if (*jwks.Set)(nil).Len() != 0 {
		t.Fatal("nil len")
	}
	if _, ok := (*jwks.Set)(nil).Key("x"); ok {
		t.Fatal("nil key")
	}
}

func TestSkipBadUseAndAlg(t *testing.T) {
	enc := rsaJWK("enc")
	enc["use"] = "enc"
	badAlg := rsaJWK("ps")
	badAlg["alg"] = "PS256"
	ecBad := ecJWK("p384")
	ecBad["crv"] = "P-384"
	ecAlg := ecJWK("es512")
	ecAlg["alg"] = "ES512"
	set, err := jwks.Parse(marshalJWKS(t, enc, badAlg, ecBad, ecAlg, rsaJWK("ok")))
	if err != nil {
		t.Fatal(err)
	}
	if set.Len() != 1 {
		t.Fatalf("len %d", set.Len())
	}
}

func TestWarmAndFetchErrors(t *testing.T) {
	var n int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		if r.URL.Path == "/bad" {
			http.Error(w, "nope", 500)
			return
		}
		if r.URL.Path == "/notjson" {
			_, _ = w.Write([]byte("not-json"))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{rsaJWK("k1")}})
	}))
	defer srv.Close()

	c := jwks.NewCache([]config.AuthorizationServer{
		{Issuer: "http://as", JWKSURI: srv.URL},
	}, time.Second)
	if err := c.Warm(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !c.Fetched("http://as") {
		t.Fatal("warm")
	}

	c = jwks.NewCache([]config.AuthorizationServer{{Issuer: "http://as", JWKSURI: srv.URL + "/bad"}}, 0)
	if err := c.Warm(context.Background()); err == nil {
		t.Fatal("expected fetch error")
	}

	c = jwks.NewCache([]config.AuthorizationServer{{Issuer: "http://as", JWKSURI: srv.URL + "/notjson"}}, 0)
	_, err := c.Lookup(context.Background(), "http://as", "k1")
	if err == nil {
		t.Fatal("expected parse error")
	}

	c = jwks.NewCache([]config.AuthorizationServer{{}}, -time.Second).WithClient(http.DefaultClient).WithNow(time.Now)
	if _, err := c.Lookup(context.Background(), "", "k"); kindOf(err) != jwks.KindUnknownIssuer {
		t.Fatalf("empty issuer %v", err)
	}
	c = jwks.NewCache(nil, 0).WithClient(nil).WithNow(nil)
	if _, err := c.Lookup(context.Background(), "x", "y"); kindOf(err) != jwks.KindUnknownIssuer {
		t.Fatalf("%v", err)
	}
	if (*jwks.Cache)(nil).Fetched("x") {
		t.Fatal("nil fetched")
	}
	if _, err := (*jwks.Cache)(nil).Lookup(context.Background(), "x", "y"); kindOf(err) != jwks.KindUnknownIssuer {
		t.Fatalf("nil lookup %v", err)
	}
	if err := (*jwks.Cache)(nil).Warm(context.Background()); kindOf(err) != jwks.KindUnknownIssuer {
		t.Fatalf("nil warm %v", err)
	}
}

func TestHTTPSAndLocalhost(t *testing.T) {
	c := jwks.NewCache([]config.AuthorizationServer{{
		Issuer: "https://as.example", JWKSURI: "https://127.0.0.1/jwks.json",
	}}, 0)
	_, err := c.Lookup(context.Background(), "https://as.example", "k")
	if err == nil {
		t.Fatal("expected network error for closed port")
	}

	c = jwks.NewCache([]config.AuthorizationServer{{
		Issuer: "http://as", JWKSURI: "http://user@127.0.0.1/jwks",
	}}, 0)
	if _, err := c.Lookup(context.Background(), "http://as", "k"); kindOf(err) != jwks.KindURL {
		t.Fatalf("userinfo %v", err)
	}

	c = jwks.NewCache([]config.AuthorizationServer{{
		Issuer: "http://as", JWKSURI: "ftp://127.0.0.1/jwks",
	}}, 0)
	if _, err := c.Lookup(context.Background(), "http://as", "k"); kindOf(err) != jwks.KindURL {
		t.Fatalf("%v", err)
	}

	c = jwks.NewCache([]config.AuthorizationServer{{
		Issuer: "http://as", JWKSURI: "http://localhost:1/jwks",
	}}, 0)
	_, err = c.Lookup(context.Background(), "http://as", "k")
	if err == nil {
		t.Fatal("expected fetch fail")
	}
}

func TestErrorHelpers(t *testing.T) {
	if (*jwks.Error)(nil).Error() != "" {
		t.Fatal("nil")
	}
	if _, ok := jwks.AsError(nil); ok {
		t.Fatal("as nil")
	}
	_, err := jwks.Parse(nil)
	if err == nil || err.Error() == "" {
		t.Fatal("message")
	}
}

func TestKeepOldSetOnFailedRefresh(t *testing.T) {
	var ok atomicBool
	ok.set(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ok.get() {
			http.Error(w, "down", 500)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{rsaJWK("k1")}})
	}))
	defer srv.Close()
	now := time.Now()
	c := jwks.NewCache([]config.AuthorizationServer{{Issuer: "http://as", JWKSURI: srv.URL}}, 0).WithNow(func() time.Time { return now })
	if _, err := c.Lookup(context.Background(), "http://as", "k1"); err != nil {
		t.Fatal(err)
	}
	ok.set(false)
	if _, err := c.Lookup(context.Background(), "http://as", "k1"); err != nil {
		t.Fatal(err)
	}
}

type atomicBool struct{ v bool }

func (a *atomicBool) set(v bool) { a.v = v }
func (a *atomicBool) get() bool  { return a.v }

func TestMalformedJWKBase64(t *testing.T) {
	set, err := jwks.Parse(marshalJWKS(t, map[string]any{"kty": "RSA", "kid": "b", "n": "!!!", "e": "AQAB"}))
	if err != nil {
		t.Fatal(err)
	}
	if set.Len() != 0 {
		t.Fatal("accepted bad n")
	}
	even := rsaJWK("even")
	even["e"] = b64([]byte{4})
	off := ecJWK("off")
	off["x"] = b64([]byte{1})
	off["y"] = b64([]byte{1})
	set, err = jwks.Parse(marshalJWKS(t, even, off))
	if err != nil {
		t.Fatal(err)
	}
	if set.Len() != 0 {
		t.Fatal("accepted bad e/point")
	}
}
