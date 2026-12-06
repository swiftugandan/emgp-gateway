package jwks_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/identity/jwks"
)

func TestLookupUnknownKidRefreshesOnce(t *testing.T) {
	var hits atomic.Int32
	var includeK2 atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		keys := []map[string]any{rsaJWK("k1")}
		if includeK2.Load() {
			keys = append(keys, rsaJWK("k2"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": keys})
	}))
	defer srv.Close()

	now := time.Now()
	c := jwks.NewCache([]config.AuthorizationServer{{
		Issuer:  "http://127.0.0.1:8092/as",
		JWKSURI: srv.URL,
	}}, 30*time.Second).WithNow(func() time.Time { return now })

	ctx := context.Background()
	if _, err := c.Lookup(ctx, "http://127.0.0.1:8092/as", "k1"); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits %d", hits.Load())
	}

	includeK2.Store(true)
	_, err := c.Lookup(ctx, "http://127.0.0.1:8092/as", "k2")
	if kindOf(err) != jwks.KindUnknownKey {
		t.Fatalf("want unknown kid before refresh window, got %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("refreshed inside min window: hits %d", hits.Load())
	}

	now = now.Add(31 * time.Second)
	if _, err := c.Lookup(ctx, "http://127.0.0.1:8092/as", "k2"); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected one refresh, hits %d", hits.Load())
	}
	if !c.Fetched("http://127.0.0.1:8092/as") {
		t.Fatal("fetched")
	}
}

func TestLookupDoesNotTryOtherKeys(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{rsaJWK("k1")}})
	}))
	defer srv.Close()
	c := jwks.NewCache([]config.AuthorizationServer{{
		Issuer:  "http://as",
		JWKSURI: srv.URL,
	}}, 0)
	_, err := c.Lookup(context.Background(), "http://as", "k2")
	if kindOf(err) != jwks.KindUnknownKey {
		t.Fatalf("%v", err)
	}
}

func TestLookupUnknownIssuerDoesNotFetch(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"keys":[]}`))
	}))
	defer srv.Close()
	c := jwks.NewCache([]config.AuthorizationServer{{
		Issuer:  "http://as",
		JWKSURI: srv.URL,
	}}, 0)
	_, err := c.Lookup(context.Background(), "http://as/idp", "k1")
	if kindOf(err) != jwks.KindUnknownIssuer {
		t.Fatalf("%v", err)
	}
	if hits.Load() != 0 {
		t.Fatal("fetched unconfigured issuer")
	}
}

func TestNoRedirectsAndSizeCap(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/gone", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/jwks", http.StatusFound)
	})
	mux.HandleFunc("/huge", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = io.Copy(w, io.LimitReader(neverEnding('x'), (1<<20)+2))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := jwks.NewCache([]config.AuthorizationServer{{
		Issuer:  "http://as",
		JWKSURI: srv.URL + "/gone",
	}}, 0)
	_, err := c.Lookup(context.Background(), "http://as", "k")
	if err == nil {
		t.Fatal("followed redirect")
	}

	c = jwks.NewCache([]config.AuthorizationServer{{
		Issuer:  "http://as",
		JWKSURI: srv.URL + "/huge",
	}}, 0)
	_, err = c.Lookup(context.Background(), "http://as", "k")
	if kindOf(err) != jwks.KindTooLarge {
		t.Fatalf("size: %v", err)
	}
}

func TestRejectsNonLoopbackHTTP(t *testing.T) {
	c := jwks.NewCache([]config.AuthorizationServer{{
		Issuer:  "https://as.example",
		JWKSURI: "http://example.com/jwks.json",
	}}, 0)
	_, err := c.Lookup(context.Background(), "https://as.example", "k")
	if kindOf(err) != jwks.KindURL {
		t.Fatalf("%v", err)
	}
}

type neverEnding byte

func (n neverEnding) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = byte(n)
	}
	return len(p), nil
}
