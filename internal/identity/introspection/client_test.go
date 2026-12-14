package introspection_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/identity/introspection"
)

const (
	clientID     = "emgp-resource-server-client"
	clientSecret = "introspection-client-secret"
	token        = "access-token-under-test"
	secretEnv    = "EMGP_INTROSPECTION_TEST_SECRET"
)

func cfgFor(url string, bound time.Duration) config.Revocation {
	return config.Revocation{
		IntrospectionURL: url,
		Bound:            config.Duration(bound),
		ClientID:         clientID,
		ClientSecretEnv:  secretEnv,
	}
}

func mustClient(t *testing.T, url string, bound time.Duration) *introspection.Client {
	t.Helper()
	t.Setenv(secretEnv, clientSecret)
	c, err := introspection.New(cfgFor(url, bound))
	if err != nil {
		t.Fatal(err)
	}
	if c == nil {
		t.Fatal("nil client")
	}
	return c
}

func introServer(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	return httptest.NewServer(h)
}

func decodeFormToken(t *testing.T, r *http.Request) string {
	t.Helper()
	if err := r.ParseForm(); err != nil {
		t.Fatal(err)
	}
	return r.Form.Get("token")
}

func writeActive(w http.ResponseWriter, active bool) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"active": active, "token_type": "Bearer"})
}

func TestNewEmptyURLDisabled(t *testing.T) {
	c, err := introspection.New(config.Revocation{})
	if err != nil || c != nil {
		t.Fatalf("got %v %v", c, err)
	}
}

func TestNewRequiresCredentialsAndURL(t *testing.T) {
	t.Setenv(secretEnv, clientSecret)
	_, err := introspection.New(config.Revocation{
		IntrospectionURL: "http://127.0.0.1:8092/as/introspect",
		ClientSecretEnv:  secretEnv,
	})
	if kindOf(err) != introspection.KindConfig {
		t.Fatalf("missing client_id: %v", err)
	}
	_, err = introspection.New(config.Revocation{
		IntrospectionURL: "http://127.0.0.1:8092/as/introspect",
		ClientID:         clientID,
	})
	if kindOf(err) != introspection.KindConfig {
		t.Fatalf("missing secret: %v", err)
	}
	_, err = introspection.New(config.Revocation{
		IntrospectionURL: "http://example.com/introspect",
		ClientID:         clientID,
		ClientSecretEnv:  secretEnv,
	})
	if kindOf(err) != introspection.KindURL {
		t.Fatalf("non-loopback http: %v", err)
	}
	_, err = introspection.New(config.Revocation{
		IntrospectionURL: "not-a-url",
		ClientID:         clientID,
		ClientSecretEnv:  secretEnv,
	})
	if kindOf(err) != introspection.KindURL {
		t.Fatalf("bad url: %v", err)
	}
	_, err = introspection.New(config.Revocation{
		IntrospectionURL: "http://user:pass@127.0.0.1/introspect",
		ClientID:         clientID,
		ClientSecretEnv:  secretEnv,
	})
	if kindOf(err) != introspection.KindURL {
		t.Fatalf("userinfo: %v", err)
	}
	_, err = introspection.New(config.Revocation{
		IntrospectionURL: "http://127.0.0.1:8092/as/introspect",
		Bound:            config.Duration(-time.Second),
		ClientID:         clientID,
		ClientSecretEnv:  secretEnv,
	})
	if kindOf(err) != introspection.KindConfig {
		t.Fatalf("negative bound: %v", err)
	}
}

func TestActiveTrueAndFalse(t *testing.T) {
	var gotToken string
	var user, pass string
	var okAuth bool
	srv := introServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method %s", r.Method)
		}
		if r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			t.Errorf("content-type %s", r.Header.Get("Content-Type"))
		}
		user, pass, okAuth = r.BasicAuth()
		gotToken = decodeFormToken(t, r)
		writeActive(w, r.Form.Get("token") == token)
	})
	defer srv.Close()

	c := mustClient(t, srv.URL, 0)
	active, err := c.Active(context.Background(), token)
	if err != nil || !active {
		t.Fatalf("active: %v %v", active, err)
	}
	if !okAuth || user != clientID || pass != clientSecret {
		t.Fatalf("basic auth %v %q %q", okAuth, user, pass)
	}
	if gotToken != token {
		t.Fatalf("posted token %q", gotToken)
	}

	active, err = c.Active(context.Background(), "other")
	if err != nil || active {
		t.Fatalf("inactive: %v %v", active, err)
	}
}

func TestActiveFailClosed(t *testing.T) {
	cases := []struct {
		name string
		h    http.HandlerFunc
		kind introspection.Kind
	}{
		{"http 500", func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "nope", http.StatusInternalServerError)
		}, introspection.KindFetch},
		{"http 401", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		}, introspection.KindFetch},
		{"not json", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("not-json"))
		}, introspection.KindMalformed},
		{"missing active", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"token_type":"Bearer"}`))
		}, introspection.KindMalformed},
		{"duplicate active", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"active":true,"active":false}`))
		}, introspection.KindDuplicate},
		{"trailing json", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"active":true} extra`))
		}, introspection.KindMalformed},
		{"json array", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`[true]`))
		}, introspection.KindMalformed},
		{"too large", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = io.Copy(w, io.LimitReader(neverEnding('x'), (64<<10)+2))
		}, introspection.KindTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := introServer(t, tc.h)
			defer srv.Close()
			c := mustClient(t, srv.URL, 0)
			active, err := c.Active(context.Background(), token)
			if active {
				t.Fatal("fail-closed must not report active")
			}
			if kindOf(err) != tc.kind {
				t.Fatalf("kind=%v err=%v", kindOf(err), err)
			}
			if err != nil && strings.Contains(err.Error(), token) {
				t.Fatalf("token leaked: %v", err)
			}
		})
	}
}

func TestActiveNetworkErrorFailClosed(t *testing.T) {
	srv := introServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeActive(w, true)
	})
	c := mustClient(t, srv.URL, 0)
	srv.Close()
	active, err := c.Active(context.Background(), token)
	if active || err == nil {
		t.Fatalf("want fetch error, got %v %v", active, err)
	}
	if kindOf(err) != introspection.KindFetch {
		t.Fatalf("kind %v %v", kindOf(err), err)
	}
}

func TestActiveRejectsRedirect(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/gone", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/introspect", http.StatusFound)
	})
	mux.HandleFunc("/introspect", func(w http.ResponseWriter, r *http.Request) {
		writeActive(w, true)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := mustClient(t, srv.URL+"/gone", 0)
	active, err := c.Active(context.Background(), token)
	if active || err == nil {
		t.Fatalf("followed redirect: %v %v", active, err)
	}
	if kindOf(err) != introspection.KindRedirect {
		t.Fatalf("kind %v %v", kindOf(err), err)
	}
}

func TestPositiveCacheRespectsBound(t *testing.T) {
	var hits atomic.Int32
	srv := introServer(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		writeActive(w, true)
	})
	defer srv.Close()

	now := time.Now()
	c := mustClient(t, srv.URL, 2*time.Second).WithNow(func() time.Time { return now })
	if active, err := c.Active(context.Background(), token); err != nil || !active {
		t.Fatalf("%v %v", active, err)
	}
	if active, err := c.Active(context.Background(), token); err != nil || !active {
		t.Fatalf("cached %v %v", active, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits %d", hits.Load())
	}

	now = now.Add(2 * time.Second)
	if active, err := c.Active(context.Background(), token); err != nil || !active {
		t.Fatalf("after bound %v %v", active, err)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected revalidate after bound, hits %d", hits.Load())
	}
}

func TestZeroBoundDoesNotCacheActive(t *testing.T) {
	var hits atomic.Int32
	srv := introServer(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		writeActive(w, true)
	})
	defer srv.Close()
	c := mustClient(t, srv.URL, 0)
	if _, err := c.Active(context.Background(), token); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Active(context.Background(), token); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 2 {
		t.Fatalf("0s bound must not cache active tokens, hits %d", hits.Load())
	}
}

func TestInactiveIsCached(t *testing.T) {
	var hits atomic.Int32
	srv := introServer(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		writeActive(w, false)
	})
	defer srv.Close()
	c := mustClient(t, srv.URL, 0)
	if active, err := c.Active(context.Background(), token); err != nil || active {
		t.Fatalf("%v %v", active, err)
	}
	if active, err := c.Active(context.Background(), token); err != nil || active {
		t.Fatalf("cached inactive %v %v", active, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("inactive should be cached, hits %d", hits.Load())
	}
}

func TestErrorsAreNotCached(t *testing.T) {
	var hits atomic.Int32
	srv := introServer(t, func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if n == 1 {
			http.Error(w, "nope", http.StatusInternalServerError)
			return
		}
		writeActive(w, true)
	})
	defer srv.Close()
	c := mustClient(t, srv.URL, 2*time.Second)
	if active, err := c.Active(context.Background(), token); active || err == nil {
		t.Fatalf("first %v %v", active, err)
	}
	if active, err := c.Active(context.Background(), token); err != nil || !active {
		t.Fatalf("recovery %v %v", active, err)
	}
	if hits.Load() != 2 {
		t.Fatalf("hits %d", hits.Load())
	}
}

func TestMissingSecretFailClosed(t *testing.T) {
	srv := introServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("must not call introspection without a secret")
		writeActive(w, true)
	})
	defer srv.Close()
	t.Setenv(secretEnv, clientSecret)
	c, err := introspection.New(cfgFor(srv.URL, 0))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(secretEnv, "")
	os.Unsetenv(secretEnv)
	active, err := c.Active(context.Background(), token)
	if active || err == nil {
		t.Fatalf("want config error, got %v %v", active, err)
	}
	if kindOf(err) != introspection.KindConfig {
		t.Fatalf("kind %v %v", kindOf(err), err)
	}
}

func TestSecretFromFile(t *testing.T) {
	srv := introServer(t, func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != clientID || pass != clientSecret {
			t.Errorf("basic auth %v %q %q", ok, user, pass)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		writeActive(w, true)
	})
	defer srv.Close()
	dir := t.TempDir()
	path := filepath.Join(dir, "secret")
	if err := os.WriteFile(path, []byte(clientSecret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := introspection.New(config.Revocation{
		IntrospectionURL: srv.URL,
		ClientID:         clientID,
		ClientSecretFile: path,
	})
	if err != nil {
		t.Fatal(err)
	}
	active, err := c.Active(context.Background(), token)
	if err != nil || !active {
		t.Fatalf("%v %v", active, err)
	}
}

func TestEmptyTokenIsInactive(t *testing.T) {
	srv := introServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("empty token must not be posted")
	})
	defer srv.Close()
	c := mustClient(t, srv.URL, 0)
	active, err := c.Active(context.Background(), "")
	if err != nil || active {
		t.Fatalf("%v %v", active, err)
	}
}

func TestNilClientFailClosed(t *testing.T) {
	var c *introspection.Client
	active, err := c.Active(context.Background(), token)
	if active || kindOf(err) != introspection.KindConfig {
		t.Fatalf("%v %v", active, err)
	}
}

func TestWithClientAndHTTPSURL(t *testing.T) {
	t.Setenv(secretEnv, clientSecret)
	c, err := introspection.New(config.Revocation{
		IntrospectionURL: "https://as.example/introspect",
		ClientID:         clientID,
		ClientSecretEnv:  secretEnv,
	})
	if err != nil {
		t.Fatal(err)
	}
	c.WithClient(nil)
	c.WithClient(&http.Client{
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, failFetch
		}),
	})
	active, err := c.Active(context.Background(), token)
	if active || err == nil {
		t.Fatalf("%v %v", active, err)
	}
}

func TestLocalhostAndEmptySecretFile(t *testing.T) {
	t.Setenv(secretEnv, clientSecret)
	c, err := introspection.New(config.Revocation{
		IntrospectionURL: "http://localhost:8092/as/introspect",
		ClientID:         clientID,
		ClientSecretEnv:  secretEnv,
	})
	if err != nil || c == nil {
		t.Fatalf("%v %v", c, err)
	}

	path := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(path, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err = introspection.New(config.Revocation{
		IntrospectionURL: "http://127.0.0.1:8092/as/introspect",
		ClientID:         clientID,
		ClientSecretFile: path,
	})
	if err != nil {
		t.Fatal(err)
	}
	active, err := c.Active(context.Background(), token)
	if active || kindOf(err) != introspection.KindConfig {
		t.Fatalf("empty secret file: %v %v", active, err)
	}

	c, err = introspection.New(config.Revocation{
		IntrospectionURL: "http://127.0.0.1:8092/as/introspect",
		ClientID:         clientID,
		ClientSecretFile: filepath.Join(t.TempDir(), "missing"),
	})
	if err != nil {
		t.Fatal(err)
	}
	active, err = c.Active(context.Background(), token)
	if active || kindOf(err) != introspection.KindConfig {
		t.Fatalf("missing secret file: %v %v", active, err)
	}
}

func TestCacheEvictsWhenFull(t *testing.T) {
	srv := introServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeActive(w, true)
	})
	defer srv.Close()
	c := mustClient(t, srv.URL, time.Minute)
	for i := 0; i < 1025; i++ {
		tok := token + "-" + strconv.Itoa(i)
		if active, err := c.Active(context.Background(), tok); err != nil || !active {
			t.Fatalf("%d %v %v", i, active, err)
		}
	}
}

func TestNestedDuplicateJSON(t *testing.T) {
	srv := introServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"active":true,"extra":{"k":1,"k":2}}`))
	})
	defer srv.Close()
	c := mustClient(t, srv.URL, 0)
	active, err := c.Active(context.Background(), token)
	if active || kindOf(err) != introspection.KindDuplicate {
		t.Fatalf("%v %v", active, err)
	}
}

func TestBoundLongerThanDefaultInactiveTTL(t *testing.T) {
	t.Setenv(secretEnv, clientSecret)
	c, err := introspection.New(config.Revocation{
		IntrospectionURL: "http://127.0.0.1:8092/as/introspect",
		Bound:            config.Duration(10 * time.Minute),
		ClientID:         clientID,
		ClientSecretEnv:  secretEnv,
	})
	if err != nil || c == nil {
		t.Fatalf("%v %v", c, err)
	}
}

var failFetch = errors.New("forced transport error")

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestErrorMessagesDoNotContainToken(t *testing.T) {
	srv := introServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusBadGateway)
	})
	defer srv.Close()
	c := mustClient(t, srv.URL, 0)
	_, err := c.Active(context.Background(), "super-secret-access-token")
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "super-secret-access-token") {
		t.Fatalf("token leaked: %v", err)
	}
}

func kindOf(err error) introspection.Kind {
	e, ok := introspection.AsError(err)
	if !ok {
		return 0
	}
	return e.Kind
}

type neverEnding byte

func (n neverEnding) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = byte(n)
	}
	return len(p), nil
}
