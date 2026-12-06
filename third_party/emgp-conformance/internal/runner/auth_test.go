package runner

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emgp-project/conformance/internal/authority"
	"github.com/emgp-project/conformance/internal/config"
	"github.com/emgp-project/conformance/internal/fixture"
)

func TestAuthenticationAndEnterpriseGrantConformanceAgainstReferenceShim(t *testing.T) {
	const clientID, clientSecret = "emgp-resource-server-client", "resource-client-secret-not-for-production"
	const idpClientID, idpClientSecret = "emgp-enterprise-idp-client", "idp-client-secret-not-for-production"
	const protectedResource = "http://127.0.0.1:8080/mcp"

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	authorityBase := "http://" + listener.Addr().String()
	issuer := authorityBase + "/as"
	auth, err := authority.New(authority.Config{Listen: listener.Addr().String(), Issuer: issuer, Audience: protectedResource, ClientID: clientID, ClientSecret: clientSecret, IdPClientID: idpClientID, IdPClientSecret: idpClientSecret})
	if err != nil {
		t.Fatal(err)
	}
	authorityServer := httptest.NewUnstartedServer(auth.Handler())
	// Reuse the pre-bound listener so issuer and JWKS URLs are stable and exact.
	authorityServer.Listener.Close()
	authorityServer.Listener = listener
	authorityServer.Start()
	defer authorityServer.Close()

	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	upstreamURL, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	reverseProxy := httputil.NewSingleHostReverseProxy(upstreamURL)
	reverseProxy.Director = func(req *http.Request) {
		req.URL.Scheme = upstreamURL.Scheme
		req.URL.Host = upstreamURL.Host
		req.Host = upstreamURL.Host
		req.Header.Del("Authorization") // Reference gateway must not pass the client token upstream.
	}
	verifier := newReferenceVerifier(t, issuer, protectedResource)
	proxy := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodGet && req.URL.Path == "/.well-known/oauth-protected-resource/mcp" {
			_ = json.NewEncoder(w).Encode(map[string]any{"resource": protectedResource, "authorization_servers": []string{issuer}, "scopes_supported": []string{"mcp:read"}})
			return
		}
		if req.URL.Path != "/mcp" {
			http.NotFound(w, req)
			return
		}
		if req.Method != http.MethodPost {
			http.Error(w, "POST required", 405)
			return
		}
		body, err := io.ReadAll(req.Body)
		if err != nil {
			http.Error(w, "bad body", 400)
			return
		}
		var rpc map[string]any
		if err := json.Unmarshal(body, &rpc); err != nil {
			http.Error(w, "bad JSON", 400)
			return
		}
		method, _ := rpc["method"].(string)
		if method == "tools/call" {
			token := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
			if token == "" {
				bearerError(w, http.StatusUnauthorized, "invalid_token", "bearer token required")
				return
			}
			claims, verifyErr := verifier.verify(token)
			if verifyErr != nil {
				bearerError(w, http.StatusUnauthorized, "invalid_token", verifyErr.Error())
				return
			}
			scope, _ := claims["scope"].(string)
			if !hasScope(scope, "mcp:read") {
				bearerError(w, http.StatusForbidden, "insufficient_scope", "mcp:read is required")
				return
			}
		}
		req.Body = io.NopCloser(bytes.NewReader(body))
		reverseProxy.ServeHTTP(w, req)
	})
	gateway := httptest.NewServer(proxy)
	defer gateway.Close()

	tmp := t.TempDir()
	cfg := config.Config{
		ProfileVersion: "0.3.0",
		Gateway:        config.Gateway{Name: "Reference authorization shim", Endpoint: gateway.URL + "/mcp", ProtocolVersion: "2026-07-28", Timeout: "5s"},
		Fixture:        config.Fixture{ControlURL: upstream.URL + "/__control"},
		Auth:           config.Auth{Enabled: true, AuthorityURL: authorityServer.URL, Issuer: issuer, Audience: protectedResource, ClientID: clientID, ClientSecretEnv: "EMGP_TEST_AUTH_SECRET", IdPClientID: idpClientID, IdPClientSecretEnv: "EMGP_TEST_IDP_SECRET", RequiredScope: "mcp:read"},
		Expectations:   config.Expectations{ProtectedTool: "protected_action"},
		Run:            config.Run{Include: []string{"AUTHN-00", "AUTHN-08", "AUTHN-01", "AUTHN-02", "AUTHN-03", "AUTHN-04", "AUTHN-05", "AUTHN-06", "AUTHN-07", "AUTHZ-CC-01", "AUTHZ-CC-02", "AUTHZ-EMA-01", "AUTHZ-EMA-02", "AUTHZ-EMA-03", "AUTHZ-EMA-04", "AUTHZ-EMA-05"}, ReportPath: filepath.Join(tmp, "auth-report.json")},
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("config validation: %v", err)
	}
	t.Setenv("EMGP_TEST_AUTH_SECRET", clientSecret)
	t.Setenv("EMGP_TEST_IDP_SECRET", idpClientSecret)
	r := New(cfg, "test-auth")
	got, err := r.Run(context.Background())
	if err != nil {
		t.Fatalf("runner returned error: %v", err)
	}
	if got.Counts.Pass != 16 || got.Counts.Fail != 0 || got.Counts.Error != 0 || got.Counts.Skip != 0 {
		for _, tc := range got.Tests {
			t.Logf("%s %s: %s", tc.Status, tc.ID, tc.Message)
		}
		t.Fatalf("unexpected authentication results: %+v", got.Counts)
	}
}

type jwtVerifier struct {
	issuer   string
	audience string
	jwksURL  string
	client   *http.Client
}

func newReferenceVerifier(t *testing.T, issuer, audience string) *jwtVerifier {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	resp, err := authorityDiscovery(ctx, issuer)
	if err != nil {
		t.Fatal(err)
	}
	jwksURL, _ := resp.Body["jwks_uri"].(string)
	if jwksURL == "" {
		t.Fatal("authority discovery omitted jwks_uri")
	}
	return &jwtVerifier{issuer: issuer, audience: audience, jwksURL: jwksURL, client: &http.Client{Timeout: 3 * time.Second}}
}
func (v *jwtVerifier) verify(token string) (map[string]any, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("malformed JWT")
	}
	hb, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, err
	}
	pb, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, err
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, err
	}
	var header, claims map[string]any
	if err := json.Unmarshal(hb, &header); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(pb, &claims); err != nil {
		return nil, err
	}
	if header["alg"] != "RS256" || header["typ"] != "at+jwt" {
		return nil, fmt.Errorf("unsupported JWT algorithm or type")
	}
	resp, err := v.client.Get(v.jwksURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var set struct {
		Keys []map[string]any `json:"keys"`
	}
	if err := json.Unmarshal(body, &set); err != nil {
		return nil, err
	}
	var selected map[string]any
	for _, key := range set.Keys {
		if key["kid"] == header["kid"] {
			selected = key
			break
		}
	}
	if selected == nil {
		return nil, fmt.Errorf("unknown kid")
	}
	if selected["kty"] != "RSA" || selected["alg"] != "RS256" {
		return nil, fmt.Errorf("unsupported JWK")
	}
	nBytes, err := base64.RawURLEncoding.DecodeString(fmt.Sprint(selected["n"]))
	if err != nil {
		return nil, err
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(fmt.Sprint(selected["e"]))
	if err != nil {
		return nil, err
	}
	exponent := 0
	for _, b := range eBytes {
		exponent = exponent<<8 | int(b)
	}
	key := &rsa.PublicKey{N: new(big.Int).SetBytes(nBytes), E: exponent}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], sig); err != nil {
		return nil, fmt.Errorf("invalid signature")
	}
	if claims["iss"] != v.issuer {
		return nil, fmt.Errorf("untrusted issuer")
	}
	if claims["aud"] != v.audience {
		return nil, fmt.Errorf("wrong audience")
	}
	exp, ok := claims["exp"].(float64)
	if !ok || time.Now().Unix() >= int64(exp) {
		return nil, fmt.Errorf("expired token")
	}
	return claims, nil
}
func bearerError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer error="%s", error_description="%s"`, code, message))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": code, "error_description": message})
}
func hasScope(value, want string) bool {
	for _, scope := range strings.Fields(value) {
		if scope == want {
			return true
		}
	}
	return false
}

func TestAuthorizationServerMetadataURLUsesRFC8414PathInsertion(t *testing.T) {
	cases := []struct {
		issuer string
		want   string
	}{
		{issuer: "https://auth.example", want: "https://auth.example/.well-known/oauth-authorization-server"},
		{issuer: "https://auth.example/as", want: "https://auth.example/.well-known/oauth-authorization-server/as"},
		{issuer: "https://auth.example/tenant/as/", want: "https://auth.example/.well-known/oauth-authorization-server/tenant/as"},
	}
	for _, tc := range cases {
		t.Run(tc.issuer, func(t *testing.T) {
			got, err := authorizationServerMetadataURL(tc.issuer)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("metadata URL = %s, want %s", got, tc.want)
			}
		})
	}
	for _, issuer := range []string{"https://auth.example/as?tenant=x", "https://auth.example/as#fragment", "/relative/path"} {
		if _, err := authorizationServerMetadataURL(issuer); err == nil {
			t.Errorf("authorizationServerMetadataURL(%q) unexpectedly succeeded", issuer)
		}
	}
}
