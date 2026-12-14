package authority

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func newTestAuthority(t *testing.T, cfg Config) *Server {
	t.Helper()
	if cfg.Issuer == "" {
		cfg.Issuer = "http://127.0.0.1:8092/as"
	}
	if cfg.Audience == "" {
		cfg.Audience = "http://127.0.0.1:8080/mcp"
	}
	if cfg.ClientID == "" {
		cfg.ClientID = "test-as-client"
	}
	if cfg.ClientSecret == "" {
		cfg.ClientSecret = "test-as-secret"
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestAdminEndpointsLoopbackOnlyWithoutAdminToken(t *testing.T) {
	s := newTestAuthority(t, Config{})

	remote := httptest.NewRequest(http.MethodGet, "/__admin/state", nil)
	remote.RemoteAddr = "192.0.2.10:12345"
	remoteRecorder := httptest.NewRecorder()
	s.Handler().ServeHTTP(remoteRecorder, remote)
	if remoteRecorder.Code != http.StatusForbidden {
		t.Fatalf("remote admin call status = %d, want %d", remoteRecorder.Code, http.StatusForbidden)
	}

	local := httptest.NewRequest(http.MethodGet, "/__admin/state", nil)
	local.RemoteAddr = "127.0.0.1:12345"
	localRecorder := httptest.NewRecorder()
	s.Handler().ServeHTTP(localRecorder, local)
	if localRecorder.Code != http.StatusOK {
		t.Fatalf("loopback admin call status = %d, want %d", localRecorder.Code, http.StatusOK)
	}
}

func TestAdminEndpointsRequireConfiguredToken(t *testing.T) {
	s := newTestAuthority(t, Config{AdminToken: "a-test-admin-secret"})
	for _, tc := range []struct {
		name  string
		token string
		want  int
	}{
		{name: "missing", want: http.StatusUnauthorized},
		{name: "wrong", token: "wrong-secret", want: http.StatusUnauthorized},
		{name: "valid", token: "a-test-admin-secret", want: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/__admin/state", nil)
			req.RemoteAddr = "192.0.2.10:12345"
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}

func TestValidateListenPolicy(t *testing.T) {
	cases := []struct {
		name    string
		cfg     Config
		wantErr bool
	}{
		{name: "default loopback", cfg: Config{Issuer: "http://127.0.0.1:8092/as"}},
		{name: "public no admin token", cfg: Config{Listen: "0.0.0.0:8092", Issuer: "https://auth.example/as"}, wantErr: true},
		{name: "public no TLS", cfg: Config{Listen: "0.0.0.0:8092", Issuer: "https://auth.example/as", AdminToken: "secret"}, wantErr: true},
		{name: "public HTTP issuer", cfg: Config{Listen: "0.0.0.0:8092", Issuer: "http://auth.example/as", AdminToken: "secret", TLSCert: "cert.pem", TLSKey: "key.pem"}, wantErr: true},
		{name: "public guarded TLS", cfg: Config{Listen: "0.0.0.0:8092", Issuer: "https://auth.example/as", AdminToken: "secret", TLSCert: "cert.pem", TLSKey: "key.pem"}},
		{name: "invalid bind", cfg: Config{Listen: "not-a-host-port", Issuer: "http://127.0.0.1:8092/as"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateListenPolicy(tc.cfg)
			if (err != nil) != tc.wantErr {
				t.Fatalf("validateListenPolicy() error = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

func TestNewRequiresExpectedIssuerRoute(t *testing.T) {
	_, err := New(Config{
		Issuer: "https://auth.example/custom", Audience: "https://mcp.example/mcp",
		ClientID: "client", ClientSecret: "secret",
	})
	if err == nil {
		t.Fatal("New accepted an issuer path that does not match the authority route layout")
	}
}

func TestAuthorizationServerMetadataUsesRFC8414PathInsertion(t *testing.T) {
	s := newTestAuthority(t, Config{})
	handler := s.Handler()
	for _, tc := range []struct {
		name string
		path string
		want int
	}{
		{name: "authorization server metadata", path: "/.well-known/oauth-authorization-server/as", want: http.StatusOK},
		{name: "enterprise IdP metadata", path: "/.well-known/oauth-authorization-server/idp", want: http.StatusOK},
		{name: "legacy appended path is not RFC 8414", path: "/as/.well-known/oauth-authorization-server", want: http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
			if tc.want == http.StatusOK {
				var body map[string]any
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatalf("decode metadata: %v", err)
				}
				wantIssuer := "http://127.0.0.1:8092/as"
				if tc.path == "/.well-known/oauth-authorization-server/idp" {
					wantIssuer = "http://127.0.0.1:8092/idp"
				}
				if body["issuer"] != wantIssuer {
					t.Fatalf("metadata issuer = %v, want %s", body["issuer"], wantIssuer)
				}
			}
		})
	}
}

func TestTokenEndpointRejectsUnconfiguredOrAmbiguousResource(t *testing.T) {
	s := newTestAuthority(t, Config{})
	handler := s.Handler()
	cases := []struct {
		name      string
		resources []string
	}{
		{name: "wrong resource", resources: []string{"https://other.example/mcp"}},
		{name: "missing resource"},
		{name: "multiple resources", resources: []string{"http://127.0.0.1:8080/mcp", "https://other.example/mcp"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			form := url.Values{}
			form.Set("grant_type", "client_credentials")
			for _, resource := range tc.resources {
				form.Add("resource", resource)
			}
			req := httptest.NewRequest(http.MethodPost, "/as/token", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.SetBasicAuth("test-as-client", "test-as-secret")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
			var body map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body["error"] != "invalid_target" {
				t.Fatalf("error = %v, want invalid_target", body["error"])
			}
		})
	}
}

func TestRevokeAndIntrospectAccessToken(t *testing.T) {
	s := newTestAuthority(t, Config{})
	handler := s.Handler()

	mint := httptest.NewRequest(http.MethodPost, "/__admin/access-token", strings.NewReader(`{"subject":"user:emgp-alice","scope":"mcp:read"}`))
	mint.Header.Set("Content-Type", "application/json")
	mint.RemoteAddr = "127.0.0.1:12345"
	mintRec := httptest.NewRecorder()
	handler.ServeHTTP(mintRec, mint)
	if mintRec.Code != http.StatusOK {
		t.Fatalf("mint status = %d, body=%s", mintRec.Code, mintRec.Body.String())
	}
	var minted map[string]any
	if err := json.Unmarshal(mintRec.Body.Bytes(), &minted); err != nil {
		t.Fatal(err)
	}
	token, _ := minted["access_token"].(string)
	if token == "" {
		t.Fatal("mint omitted access_token")
	}

	introspect := func() map[string]any {
		t.Helper()
		form := url.Values{}
		form.Set("token", token)
		req := httptest.NewRequest(http.MethodPost, "/as/introspect", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.SetBasicAuth("test-as-client", "test-as-secret")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("introspect status = %d, body=%s", rec.Code, rec.Body.String())
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body
	}

	if got := introspect(); got["active"] != true {
		t.Fatalf("issued token active = %v, want true", got["active"])
	}

	revokeForm := url.Values{}
	revokeForm.Set("token", token)
	revoke := httptest.NewRequest(http.MethodPost, "/as/revoke", strings.NewReader(revokeForm.Encode()))
	revoke.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	revoke.SetBasicAuth("test-as-client", "test-as-secret")
	revokeRec := httptest.NewRecorder()
	handler.ServeHTTP(revokeRec, revoke)
	if revokeRec.Code != http.StatusOK {
		t.Fatalf("revoke status = %d, body=%s", revokeRec.Code, revokeRec.Body.String())
	}
	if revokeRec.Body.Len() != 0 {
		t.Fatalf("RFC 7009 revocation response must be empty; got %q", revokeRec.Body.String())
	}
	if got := introspect(); got["active"] != false {
		t.Fatalf("revoked token active = %v, want false", got["active"])
	}

	unknownForm := url.Values{}
	unknownForm.Set("token", "not-a-token")
	unknown := httptest.NewRequest(http.MethodPost, "/as/revoke", strings.NewReader(unknownForm.Encode()))
	unknown.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	unknown.SetBasicAuth("test-as-client", "test-as-secret")
	unknownRec := httptest.NewRecorder()
	handler.ServeHTTP(unknownRec, unknown)
	if unknownRec.Code != http.StatusOK {
		t.Fatalf("revoking an unknown token must still return HTTP 200; got %d", unknownRec.Code)
	}

	state := httptest.NewRequest(http.MethodGet, "/__admin/state", nil)
	state.RemoteAddr = "127.0.0.1:12345"
	stateRec := httptest.NewRecorder()
	handler.ServeHTTP(stateRec, state)
	if strings.Contains(stateRec.Body.String(), token) {
		t.Fatal("admin state must not include the raw access token")
	}
}

func TestRevokeRejectsMissingClientAuthentication(t *testing.T) {
	s := newTestAuthority(t, Config{})
	form := url.Values{}
	form.Set("token", "anything")
	req := httptest.NewRequest(http.MethodPost, "/as/revoke", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestAuthorizationServerMetadataAdvertisesRevocationAndIntrospection(t *testing.T) {
	s := newTestAuthority(t, Config{})
	req := httptest.NewRequest(http.MethodGet, "/.well-known/oauth-authorization-server/as", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["revocation_endpoint"] != "http://127.0.0.1:8092/as/revoke" {
		t.Fatalf("revocation_endpoint = %v", body["revocation_endpoint"])
	}
	if body["introspection_endpoint"] != "http://127.0.0.1:8092/as/introspect" {
		t.Fatalf("introspection_endpoint = %v", body["introspection_endpoint"])
	}
}

func TestValidIDTokenAudience(t *testing.T) {
	cases := []struct {
		name      string
		audience  any
		azp       any
		wantValid bool
	}{
		{name: "single string audience", audience: "idp-client", wantValid: true},
		{name: "single array audience", audience: []any{"idp-client"}, wantValid: true},
		{name: "multi audience with matching azp", audience: []any{"idp-client", "other-client"}, azp: "idp-client", wantValid: true},
		{name: "multi audience without azp", audience: []any{"idp-client", "other-client"}, wantValid: false},
		{name: "multi audience with wrong azp", audience: []any{"idp-client", "other-client"}, azp: "other-client", wantValid: false},
		{name: "wrong audience", audience: "other-client", wantValid: false},
		{name: "duplicate audience", audience: []any{"idp-client", "idp-client"}, azp: "idp-client", wantValid: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := validIDTokenAudience(tc.audience, tc.azp, "idp-client"); got != tc.wantValid {
				t.Fatalf("validIDTokenAudience() = %v, want %v", got, tc.wantValid)
			}
		})
	}
}
