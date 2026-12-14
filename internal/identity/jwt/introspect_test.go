package jwt_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/identity/jwt"
)

const introSecretEnv = "EMGP_JWT_INTROSPECTION_SECRET"

func authCfgWithRevocation(jwksURL, introURL string, bound time.Duration) config.Auth {
	cfg := authCfg(jwksURL)
	cfg.Revocation = config.Revocation{
		IntrospectionURL: introURL,
		Bound:            config.Duration(bound),
		ClientID:         "emgp-resource-server-client",
		ClientSecretEnv:  introSecretEnv,
	}
	return cfg
}

func TestAuthenticateIntrospectionActive(t *testing.T) {
	t.Setenv(introSecretEnv, "jwt-intro-secret")
	jwks := jwksServer(t, "k1")
	defer jwks.Close()
	intro := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "emgp-resource-server-client" || pass != "jwt-intro-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"active": true})
	}))
	defer intro.Close()

	a := jwt.NewAuthenticator(authCfgWithRevocation(jwks.URL, intro.URL, 2*time.Second))
	p, err := a.Authenticate(context.Background(), reqWithBearer(signRS(t, "k1", "at+jwt", defaultClaims(time.Now()))), route())
	if err != nil {
		t.Fatal(err)
	}
	if p.Subject != "user:emgp-alice" {
		t.Fatalf("%+v", p)
	}
}

func TestAuthenticateIntrospectionInactive(t *testing.T) {
	t.Setenv(introSecretEnv, "jwt-intro-secret")
	jwks := jwksServer(t, "k1")
	defer jwks.Close()
	intro := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"active": false})
	}))
	defer intro.Close()

	a := jwt.NewAuthenticator(authCfgWithRevocation(jwks.URL, intro.URL, 0))
	_, err := a.Authenticate(context.Background(), reqWithBearer(signRS(t, "k1", "at+jwt", defaultClaims(time.Now()))), route())
	ge, _ := gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonInvalidToken || ge.HTTPStatus != 401 {
		t.Fatalf("%+v", ge)
	}
}

func TestAuthenticateIntrospectionErrorFailClosed(t *testing.T) {
	t.Setenv(introSecretEnv, "jwt-intro-secret")
	jwks := jwksServer(t, "k1")
	defer jwks.Close()
	intro := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	defer intro.Close()

	a := jwt.NewAuthenticator(authCfgWithRevocation(jwks.URL, intro.URL, 2*time.Second))
	_, err := a.Authenticate(context.Background(), reqWithBearer(signRS(t, "k1", "at+jwt", defaultClaims(time.Now()))), route())
	ge, _ := gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonInvalidToken || ge.HTTPStatus != 401 {
		t.Fatalf("fail-closed: %+v", ge)
	}
}

func TestAuthenticateDoesNotIntrospectInvalidJWT(t *testing.T) {
	t.Setenv(introSecretEnv, "jwt-intro-secret")
	jwks := jwksServer(t, "k1")
	defer jwks.Close()
	var hits atomic.Int32
	intro := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"active": true})
	}))
	defer intro.Close()

	a := jwt.NewAuthenticator(authCfgWithRevocation(jwks.URL, intro.URL, 0))
	_, err := a.Authenticate(context.Background(), reqWithBearer("not-a-jwt"), route())
	ge, _ := gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonInvalidToken {
		t.Fatalf("%+v", ge)
	}
	if hits.Load() != 0 {
		t.Fatalf("introspected invalid jwt: hits %d", hits.Load())
	}
}

func TestAuthenticateMisconfiguredIntrospectionFailClosed(t *testing.T) {
	jwks := jwksServer(t, "k1")
	defer jwks.Close()
	cfg := authCfg(jwks.URL)
	cfg.Revocation = config.Revocation{
		IntrospectionURL: "http://example.com/introspect",
		ClientID:         "emgp-resource-server-client",
		ClientSecretEnv:  introSecretEnv,
	}
	a := jwt.NewAuthenticator(cfg)
	_, err := a.Authenticate(context.Background(), reqWithBearer(signRS(t, "k1", "at+jwt", defaultClaims(time.Now()))), route())
	ge, _ := gwerr.As(err)
	if ge == nil || ge.Reason != gwerr.ReasonInvalidToken || ge.HTTPStatus != 401 {
		t.Fatalf("misconfigured introspection must fail closed: %+v", ge)
	}
}
