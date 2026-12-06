package upstreamcred_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
	"github.com/swiftugandan/emgp-gateway/internal/proxy"
	"github.com/swiftugandan/emgp-gateway/internal/upstreamcred"
)

const inbound = "inbound-secret-token"

func TestNewUnknown(t *testing.T) {
	if _, err := upstreamcred.New(config.Credential{Type: "nope"}); err == nil {
		t.Fatal("expected error")
	}
	src, err := upstreamcred.New(config.Credential{Type: "none"})
	if err != nil || src.Name() != "none" {
		t.Fatalf("%v %v", src, err)
	}
}

func TestStaticFromEnvAndFile(t *testing.T) {
	t.Setenv("EMGP_UPSTREAM_TOKEN", "upstream-env-token")
	src, err := upstreamcred.New(config.Credential{
		Type: "static", Header: "Authorization", ValueEnv: "EMGP_UPSTREAM_TOKEN", Prefix: "Bearer ",
	})
	if err != nil || src.Name() != "static" {
		t.Fatal(err)
	}
	out := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/mcp", nil)
	out.Header.Set("Authorization", "Bearer "+inbound)
	if err := src.Apply(context.Background(), out, &identity.Principal{Subject: "user:emgp-alice"}); err != nil {
		t.Fatal(err)
	}
	if out.Header.Get("Authorization") != "Bearer upstream-env-token" {
		t.Fatalf("%q", out.Header.Get("Authorization"))
	}
	if strings.Contains(out.Header.Get("Authorization"), inbound) {
		t.Fatal("inbound token leaked")
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "token")
	if err := os.WriteFile(path, []byte("file-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	src, err = upstreamcred.New(config.Credential{Type: "static", ValueFile: path})
	if err != nil {
		t.Fatal(err)
	}
	out = httptest.NewRequest(http.MethodPost, "/", nil)
	if err := src.Apply(context.Background(), out, nil); err != nil {
		t.Fatal(err)
	}
	if out.Header.Get("Authorization") != "Bearer file-token" {
		t.Fatalf("%q", out.Header.Get("Authorization"))
	}
}

func TestOAuthClientCredentials(t *testing.T) {
	t.Setenv("EMGP_OAUTH_SECRET", "s3cret")
	var sawBasic, sawGrant, sawResource string
	var n int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		body, _ := io.ReadAll(r.Body)
		sawGrant = string(body)
		sawBasic = r.Header.Get("Authorization")
		form, _ := url.ParseQuery(string(body))
		sawResource = form.Get("resource")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "minted-upstream", "expires_in": 3600})
	}))
	defer srv.Close()

	src, err := upstreamcred.New(config.Credential{
		Type:            "oauth_client_credentials",
		TokenURL:        srv.URL,
		ClientID:        "emgp-gateway",
		ClientSecretEnv: "EMGP_OAUTH_SECRET",
		Resource:        "http://127.0.0.1:8091/mcp",
	})
	if err != nil || src.Name() != "oauth_client_credentials" {
		t.Fatal(err)
	}
	out := httptest.NewRequest(http.MethodPost, "/", nil)
	out.Header.Set("Authorization", "Bearer "+inbound)
	if err := src.Apply(context.Background(), out, nil); err != nil {
		t.Fatal(err)
	}
	if out.Header.Get("Authorization") != "Bearer minted-upstream" {
		t.Fatalf("%q", out.Header.Get("Authorization"))
	}
	if !strings.Contains(sawGrant, "grant_type=client_credentials") {
		t.Fatalf("grant %q", sawGrant)
	}
	wantBasic := "Basic " + base64.StdEncoding.EncodeToString([]byte("emgp-gateway:s3cret"))
	if sawBasic != wantBasic {
		t.Fatalf("basic %q", sawBasic)
	}
	if sawResource != "http://127.0.0.1:8091/mcp" {
		t.Fatalf("resource %q", sawResource)
	}
	out2 := httptest.NewRequest(http.MethodPost, "/", nil)
	if err := src.Apply(context.Background(), out2, nil); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("cache miss %d", n)
	}
}

func TestNoPassthroughWithForwarder(t *testing.T) {
	types := []struct {
		name string
		cred config.Credential
		want string
		env  map[string]string
	}{
		{
			name: "none",
			cred: config.Credential{Type: "none"},
			want: "",
		},
		{
			name: "static",
			cred: config.Credential{Type: "static", ValueEnv: "EMGP_UPSTREAM_TOKEN", Prefix: "Bearer "},
			want: "Bearer upstream-static",
			env:  map[string]string{"EMGP_UPSTREAM_TOKEN": "upstream-static"},
		},
	}
	for _, tc := range types {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			var saw string
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				saw = r.Header.Get("Authorization")
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","result":{}}`))
			}))
			defer up.Close()
			src, err := upstreamcred.New(tc.cred)
			if err != nil {
				t.Fatal(err)
			}
			fwd, err := proxy.NewForwarder(&config.Route{ID: "t", Upstream: config.Upstream{URL: up.URL}}, src, proxy.ForwarderOptions{})
			if err != nil {
				t.Fatal(err)
			}
			raw := []byte(`{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"echo"}}`)
			req, err := mcp.ParseRequest(raw)
			if err != nil {
				t.Fatal(err)
			}
			httpReq := httptest.NewRequest(http.MethodPost, "/mcp", nil)
			httpReq.Header.Set("Authorization", "Bearer "+inbound)
			ex := &pipeline.Exchange{HTTP: httpReq, Req: req}
			if _, err := fwd.Forward(context.Background(), ex, true); err != nil {
				t.Fatal(err)
			}
			if saw != tc.want {
				t.Fatalf("upstream Authorization %q want %q", saw, tc.want)
			}
			if strings.Contains(saw, inbound) {
				t.Fatal("inbound token reached upstream")
			}
		})
	}
}

func TestOAuthNoPassthroughWithForwarder(t *testing.T) {
	t.Setenv("EMGP_OAUTH_SECRET", "s")
	tok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "oauth-up", "expires_in": 3600})
	}))
	defer tok.Close()
	var saw string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		saw = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":"1","result":{}}`))
	}))
	defer up.Close()
	src, err := upstreamcred.New(config.Credential{
		Type: "oauth_client_credentials", TokenURL: tok.URL, ClientID: "c", ClientSecretEnv: "EMGP_OAUTH_SECRET",
	})
	if err != nil {
		t.Fatal(err)
	}
	fwd, err := proxy.NewForwarder(&config.Route{ID: "t", Upstream: config.Upstream{URL: up.URL}}, src, proxy.ForwarderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"echo"}}`)
	req, err := mcp.ParseRequest(raw)
	if err != nil {
		t.Fatal(err)
	}
	httpReq := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	httpReq.Header.Set("Authorization", "Bearer "+inbound)
	if _, err := fwd.Forward(context.Background(), &pipeline.Exchange{HTTP: httpReq, Req: req}, true); err != nil {
		t.Fatal(err)
	}
	if saw != "Bearer oauth-up" {
		t.Fatalf("%q", saw)
	}
}

func TestOAuthRejectsRemoteHTTP(t *testing.T) {
	_, err := upstreamcred.New(config.Credential{
		Type: "oauth_client_credentials", TokenURL: "http://example.com/token",
		ClientID: "c", ClientSecretEnv: "S",
	})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestStaticMissingEnv(t *testing.T) {
	src, err := upstreamcred.New(config.Credential{Type: "static", ValueEnv: "EMGP_MISSING_UPSTREAM"})
	if err != nil {
		t.Fatal(err)
	}
	out := httptest.NewRequest(http.MethodPost, "/", nil)
	if err := src.Apply(context.Background(), out, nil); err == nil {
		t.Fatal("expected error")
	}
}

func TestOAuthCacheExpiry(t *testing.T) {
	t.Setenv("EMGP_OAUTH_SECRET", "s")
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "t", "expires_in": 1})
	}))
	defer srv.Close()
	src, err := upstreamcred.New(config.Credential{
		Type: "oauth_client_credentials", TokenURL: srv.URL, ClientID: "c", ClientSecretEnv: "EMGP_OAUTH_SECRET",
	})
	if err != nil {
		t.Fatal(err)
	}
	out := httptest.NewRequest(http.MethodPost, "/", nil)
	if err := src.Apply(context.Background(), out, nil); err != nil {
		t.Fatal(err)
	}
	if err := src.Apply(context.Background(), out, nil); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("expected refresh after exp-30s, fetches=%d", n)
	}
}

func TestCredentialErrorPaths(t *testing.T) {
	if _, err := upstreamcred.New(config.Credential{Type: "static"}); err == nil {
		t.Fatal("static missing secret")
	}
	if _, err := upstreamcred.New(config.Credential{Type: "oauth_client_credentials"}); err == nil {
		t.Fatal("oauth missing fields")
	}
	if _, err := upstreamcred.New(config.Credential{
		Type: "oauth_client_credentials", TokenURL: "http://127.0.0.1/token", ClientID: "c",
	}); err == nil {
		t.Fatal("oauth missing secret")
	}
	if _, err := upstreamcred.New(config.Credential{
		Type: "oauth_client_credentials", TokenURL: "ftp://127.0.0.1/token", ClientID: "c", ClientSecretEnv: "S",
	}); err == nil {
		t.Fatal("ftp")
	}
	if _, err := upstreamcred.New(config.Credential{
		Type: "oauth_client_credentials", TokenURL: "https://example.com/token", ClientID: "c", ClientSecretEnv: "S",
	}); err != nil {
		t.Fatal(err)
	}

	src, err := upstreamcred.New(config.Credential{Type: "static", ValueEnv: "EMGP_UPSTREAM_TOKEN"})
	if err != nil {
		t.Fatal(err)
	}
	if err := src.Apply(context.Background(), nil, nil); err == nil {
		t.Fatal("nil request")
	}

	dir := t.TempDir()
	empty := filepath.Join(dir, "empty")
	if err := os.WriteFile(empty, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	src, err = upstreamcred.New(config.Credential{Type: "static", ValueFile: empty})
	if err != nil {
		t.Fatal(err)
	}
	if err := src.Apply(context.Background(), httptest.NewRequest(http.MethodPost, "/", nil), nil); err == nil {
		t.Fatal("empty file")
	}

	t.Setenv("EMGP_OAUTH_SECRET", "s")
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
	}))
	defer bad.Close()
	src, err = upstreamcred.New(config.Credential{
		Type: "oauth_client_credentials", TokenURL: bad.URL, ClientID: "c", ClientSecretEnv: "EMGP_OAUTH_SECRET",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := src.Apply(context.Background(), httptest.NewRequest(http.MethodPost, "/", nil), nil); err == nil {
		t.Fatal("token 401")
	}

	notJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("not-json"))
	}))
	defer notJSON.Close()
	src, err = upstreamcred.New(config.Credential{
		Type: "oauth_client_credentials", TokenURL: notJSON.URL, ClientID: "c", ClientSecretEnv: "EMGP_OAUTH_SECRET",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := src.Apply(context.Background(), httptest.NewRequest(http.MethodPost, "/", nil), nil); err == nil {
		t.Fatal("bad json")
	}

	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "x"})
	}))
	defer ok.Close()
	src, err = upstreamcred.New(config.Credential{
		Type: "oauth_client_credentials", TokenURL: ok.URL, ClientID: "c", ClientSecretEnv: "EMGP_OAUTH_SECRET",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := src.Apply(context.Background(), nil, nil); err == nil {
		t.Fatal("oauth nil request")
	}
	out := httptest.NewRequest(http.MethodPost, "/", nil)
	if err := src.Apply(context.Background(), out, nil); err != nil {
		t.Fatal(err)
	}
	if out.Header.Get("Authorization") != "Bearer x" {
		t.Fatal(out.Header.Get("Authorization"))
	}
}
