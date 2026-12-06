package jwt_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/identity/jwt"
)

func jwksServer(t *testing.T, kids ...string) *httptest.Server {
	t.Helper()
	keys := make([]map[string]any, 0, len(kids))
	for _, k := range kids {
		keys = append(keys, rsaJWK(k))
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": keys})
	}))
}

func authCfg(jwksURL string) config.Auth {
	return config.Auth{
		Mode: "jwt",
		AuthorizationServers: []config.AuthorizationServer{{
			Issuer: iss, JWKSURI: jwksURL,
		}},
		AcceptedAlgs:   []string{"RS256", "ES256"},
		RequireTyp:     "at+jwt",
		ClockSkew:      config.Duration(time.Minute),
		JWKSMinRefresh: config.Duration(30 * time.Second),
	}
}

func route() *config.Route {
	return &config.Route{ID: "fixture", Path: "/mcp", Resource: aud}
}

func reqWithBearer(token string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/mcp", nil)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	return r
}

func TestAuthenticateValidToken(t *testing.T) {
	srv := jwksServer(t, "k1")
	defer srv.Close()
	a := jwt.NewAuthenticator(authCfg(srv.URL))
	now := time.Now()
	tok := signRS(t, "k1", "at+jwt", defaultClaims(now))
	p, err := a.Authenticate(context.Background(), reqWithBearer(tok), route())
	if err != nil {
		t.Fatal(err)
	}
	if p.Subject != "user:emgp-alice" || p.Issuer != iss {
		t.Fatalf("%+v", p)
	}
}

func TestAuthenticateMissingAndInvalid(t *testing.T) {
	srv := jwksServer(t, "k1")
	defer srv.Close()
	a := jwt.NewAuthenticator(authCfg(srv.URL))
	now := time.Now()
	rt := route()

	_, err := a.Authenticate(context.Background(), reqWithBearer(""), rt)
	ge, _ := gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonMissingToken || ge.HTTPStatus != 401 {
		t.Fatalf("missing: %+v", ge)
	}
	if !strings.Contains(ge.WWWAuthenticate, `resource_metadata="http://127.0.0.1:8080/.well-known/oauth-protected-resource/mcp"`) {
		t.Fatalf("challenge %s", ge.WWWAuthenticate)
	}

	_, err = a.Authenticate(context.Background(), reqWithBearer("not-a-jwt"), rt)
	ge, _ = gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonInvalidToken {
		t.Fatalf("malformed: %+v", ge)
	}
	if !strings.Contains(ge.WWWAuthenticate, `error="invalid_token"`) {
		t.Fatalf("challenge %s", ge.WWWAuthenticate)
	}

	c := defaultClaims(now)
	c["iss"] = iss + "/idp"
	_, err = a.Authenticate(context.Background(), reqWithBearer(signRS(t, "k1", "at+jwt", c)), rt)
	ge, _ = gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonInvalidToken {
		t.Fatalf("idp issuer: %+v", ge)
	}

	_, err = a.Authenticate(context.Background(), reqWithBearer(signRS(t, "unknown-emgp-signing-key", "at+jwt", defaultClaims(now))), rt)
	ge, _ = gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonInvalidToken {
		t.Fatalf("unknown kid: %+v", ge)
	}

	_, err = a.Authenticate(context.Background(), reqWithBearer(signRS(t, "k1", "oauth-id-jag+jwt", defaultClaims(now))), rt)
	ge, _ = gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonInvalidToken {
		t.Fatalf("id-jag: %+v", ge)
	}

	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Header.Set("Authorization", "Basic abc")
	_, err = a.Authenticate(context.Background(), r, rt)
	ge, _ = gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonInvalidToken {
		t.Fatalf("basic: %+v", ge)
	}
}

func TestAuthenticateDoesNotReadQueryToken(t *testing.T) {
	srv := jwksServer(t, "k1")
	defer srv.Close()
	a := jwt.NewAuthenticator(authCfg(srv.URL))
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/mcp?access_token=secret", nil)
	_, err := a.Authenticate(context.Background(), r, route())
	ge, _ := gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonMissingToken {
		t.Fatalf("%+v", ge)
	}
}

func TestAuthenticateClientAndEMAPrincipals(t *testing.T) {
	srv := jwksServer(t, "k1")
	defer srv.Close()
	a := jwt.NewAuthenticator(authCfg(srv.URL))
	now := time.Now()

	cc := defaultClaims(now)
	cc["sub"] = "emgp-resource-server-client"
	cc["principal_type"] = "client"
	p, err := a.Authenticate(context.Background(), reqWithBearer(signRS(t, "k1", "at+jwt", cc)), route())
	if err != nil {
		t.Fatal(err)
	}
	if p.Type != "client" || p.Subject != "emgp-resource-server-client" {
		t.Fatalf("%+v", p)
	}

	ema := defaultClaims(now)
	ema["authn_method"] = "enterprise-managed-authorization"
	p, err = a.Authenticate(context.Background(), reqWithBearer(signRS(t, "k1", "at+jwt", ema)), route())
	if err != nil {
		t.Fatal(err)
	}
	if p.Type != "user" || p.AuthnMethod != "enterprise-managed-authorization" {
		t.Fatalf("%+v", p)
	}
}

func TestAuthenticateExpiredAndWrongAudience(t *testing.T) {
	srv := jwksServer(t, "k1")
	defer srv.Close()
	a := jwt.NewAuthenticator(authCfg(srv.URL))
	now := time.Now()

	expired := defaultClaims(now)
	expired["exp"] = now.Unix() - 120
	expired["iat"] = now.Unix() - 180
	_, err := a.Authenticate(context.Background(), reqWithBearer(signRS(t, "k1", "at+jwt", expired)), route())
	ge, _ := gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonInvalidToken || !strings.Contains(ge.WWWAuthenticate, "token is expired") {
		t.Fatalf("%+v", ge)
	}

	wrongAud := defaultClaims(now)
	wrongAud["aud"] = []any{aud + "/other"}
	_, err = a.Authenticate(context.Background(), reqWithBearer(signRS(t, "k1", "at+jwt", wrongAud)), route())
	ge, _ = gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonInvalidToken || !strings.Contains(ge.WWWAuthenticate, "audience") {
		t.Fatalf("%+v", ge)
	}
}

func TestAuthenticateHeadersOnly(t *testing.T) {
	srv := jwksServer(t, "k1")
	defer srv.Close()
	a := jwt.NewAuthenticator(authCfg(srv.URL))
	now := time.Now()
	tok := signRS(t, "k1", "at+jwt", defaultClaims(now))

	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/mcp", strings.NewReader(`{"jsonrpc":"2.0"}`))
	r.Header.Set("Cookie", "access_token="+tok)
	_, err := a.Authenticate(context.Background(), r, route())
	ge, _ := gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonMissingToken {
		t.Fatalf("cookie: %+v", ge)
	}

	r = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/mcp", strings.NewReader("BODY"))
	r.Header.Set("Authorization", "Bearer "+tok)
	if _, err := a.Authenticate(context.Background(), r, route()); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	n, _ := r.Body.Read(buf)
	if string(buf[:n]) != "BODY" {
		t.Fatalf("body consumed: %q", buf[:n])
	}

	r = httptest.NewRequest(http.MethodPost, "/", nil)
	r.Header.Add("Authorization", "Bearer "+tok)
	r.Header.Add("Authorization", "Bearer other")
	_, err = a.Authenticate(context.Background(), r, route())
	ge, _ = gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonInvalidToken {
		t.Fatalf("dup header: %+v", ge)
	}

	_, err = a.Authenticate(context.Background(), nil, route())
	ge, _ = gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonMissingToken {
		t.Fatalf("nil request: %+v", ge)
	}

	tokNoKid := signRS(t, "", "at+jwt", defaultClaims(now))
	_, err = a.Authenticate(context.Background(), reqWithBearer(tokNoKid), route())
	ge, _ = gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonInvalidToken {
		t.Fatalf("empty kid: %+v", ge)
	}

	_, err = a.Authenticate(context.Background(), reqWithBearer(tok), &config.Route{Resource: ":"})
	ge, _ = gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonInvalidToken {
		t.Fatalf("bad resource: %+v", ge)
	}
	if strings.Contains(ge.Error(), tok) || strings.Contains(ge.WWWAuthenticate, tok) {
		t.Fatal("token leaked")
	}
}

func TestAuthenticateDefaults(t *testing.T) {
	srv := jwksServer(t, "k1")
	defer srv.Close()
	cfg := authCfg(srv.URL)
	cfg.AcceptedAlgs = nil
	cfg.RequireTyp = ""
	a := jwt.NewAuthenticator(cfg)
	p, err := a.Authenticate(context.Background(), reqWithBearer(signRS(t, "k1", "at+jwt", defaultClaims(time.Now()))), route())
	if err != nil || p == nil {
		t.Fatalf("%v %v", p, err)
	}
}
