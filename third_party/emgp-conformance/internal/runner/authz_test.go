package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/emgp-project/conformance/internal/authority"
	"github.com/emgp-project/conformance/internal/config"
	"github.com/emgp-project/conformance/internal/fixture"
	"github.com/emgp-project/conformance/internal/report"
)

func TestAUTHZ03DeniesWithoutUpstreamWhenPolicyUnavailable(t *testing.T) {
	dir := t.TempDir()
	down := filepath.Join(dir, "policy.down")
	failHook := writeHook(t, dir, "policy-fail", "touch '"+down+"'")
	restoreHook := writeHook(t, dir, "policy-restore", "rm -f '"+down+"'")

	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(policyAware(t, upstream.URL, down, true)))
	defer gateway.Close()

	t.Setenv("EMGP_HOOK_POLICY_UNAVAILABLE", failHook)
	t.Setenv("EMGP_HOOK_POLICY_RESTORE", restoreHook)
	hooks := &config.Hooks{
		PolicyUnavailableCommandEnv: "EMGP_HOOK_POLICY_UNAVAILABLE",
		PolicyRestoreCommandEnv:     "EMGP_HOOK_POLICY_RESTORE",
	}
	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", hooks, "AUTHZ-03")
	requireStatus(t, got, "AUTHZ-03", "PASS")
}

func TestAUTHZ03FailsWhenGatewayStillSucceeds(t *testing.T) {
	dir := t.TempDir()
	failHook := writeHook(t, dir, "policy-fail", "true")
	restoreHook := writeHook(t, dir, "policy-restore", "true")

	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(forwardTo(t, upstream.URL)))
	defer gateway.Close()

	t.Setenv("EMGP_HOOK_POLICY_UNAVAILABLE", failHook)
	t.Setenv("EMGP_HOOK_POLICY_RESTORE", restoreHook)
	hooks := &config.Hooks{
		PolicyUnavailableCommandEnv: "EMGP_HOOK_POLICY_UNAVAILABLE",
		PolicyRestoreCommandEnv:     "EMGP_HOOK_POLICY_RESTORE",
	}
	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", hooks, "AUTHZ-03")
	requireStatus(t, got, "AUTHZ-03", "FAIL")
}

func TestAUTHZ03FailsWhenDeniedRequestStillReachesUpstream(t *testing.T) {
	dir := t.TempDir()
	down := filepath.Join(dir, "policy.down")
	failHook := writeHook(t, dir, "policy-fail", "touch '"+down+"'")
	restoreHook := writeHook(t, dir, "policy-restore", "rm -f '"+down+"'")

	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(policyAware(t, upstream.URL, down, false)))
	defer gateway.Close()

	t.Setenv("EMGP_HOOK_POLICY_UNAVAILABLE", failHook)
	t.Setenv("EMGP_HOOK_POLICY_RESTORE", restoreHook)
	hooks := &config.Hooks{
		PolicyUnavailableCommandEnv: "EMGP_HOOK_POLICY_UNAVAILABLE",
		PolicyRestoreCommandEnv:     "EMGP_HOOK_POLICY_RESTORE",
	}
	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", hooks, "AUTHZ-03")
	requireStatus(t, got, "AUTHZ-03", "FAIL")
}

func TestAUTHZ03FailsWhenGatewayNeverServed(t *testing.T) {
	dir := t.TempDir()
	failHook := writeHook(t, dir, "policy-fail", "true")
	restoreHook := writeHook(t, dir, "policy-restore", "true")
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer gateway.Close()

	t.Setenv("EMGP_HOOK_POLICY_UNAVAILABLE", failHook)
	t.Setenv("EMGP_HOOK_POLICY_RESTORE", restoreHook)
	hooks := &config.Hooks{
		PolicyUnavailableCommandEnv: "EMGP_HOOK_POLICY_UNAVAILABLE",
		PolicyRestoreCommandEnv:     "EMGP_HOOK_POLICY_RESTORE",
	}
	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", hooks, "AUTHZ-03")
	requireStatus(t, got, "AUTHZ-03", "FAIL")
}

func TestAUTHZ03SkipsWhenHooksAreMissing(t *testing.T) {
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(forwardTo(t, upstream.URL)))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "AUTHZ-03")
	requireStatus(t, got, "AUTHZ-03", "SKIP")
	if got.Counts.Pass != 0 {
		t.Fatalf("missing policy hooks must never PASS AUTHZ-03: %+v", got.Counts)
	}
}

func TestAUTHZ06DeniesRevokedTokenWithinBound(t *testing.T) {
	env := startIdentityEnv(t)
	gateway := httptest.NewServer(protocolGate(revocationAware(t, env.upstream.URL, env.issuer, env.audience, env.clientID, env.clientSecret, true)))
	defer gateway.Close()

	got := runAUTHZ06(t, gateway.URL+"/mcp", env, "0s")
	requireStatus(t, got, "AUTHZ-06", "PASS")
}

func TestAUTHZ06FailsWhenGatewayIgnoresRevocation(t *testing.T) {
	env := startIdentityEnv(t)
	gateway := httptest.NewServer(protocolGate(revocationAware(t, env.upstream.URL, env.issuer, env.audience, env.clientID, env.clientSecret, false)))
	defer gateway.Close()

	got := runAUTHZ06(t, gateway.URL+"/mcp", env, "0s")
	requireStatus(t, got, "AUTHZ-06", "FAIL")
}

func TestAUTHZ06FailsWhenGatewayNeverAcceptedTheToken(t *testing.T) {
	env := startIdentityEnv(t)
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		bearerError(w, http.StatusUnauthorized, "invalid_token", "always deny")
	}))
	defer gateway.Close()

	got := runAUTHZ06(t, gateway.URL+"/mcp", env, "0s")
	requireStatus(t, got, "AUTHZ-06", "FAIL")
}

func TestAUTHZ06SkipsWhenAuthIsDisabled(t *testing.T) {
	upstream := httptest.NewServer(fixture.New().Handler())
	defer upstream.Close()
	gateway := httptest.NewServer(protocolGate(forwardTo(t, upstream.URL)))
	defer gateway.Close()

	got := runSelected(t, gateway.URL+"/mcp", upstream.URL+"/__control", nil, "AUTHZ-06")
	requireStatus(t, got, "AUTHZ-06", "SKIP")
	if got.Counts.Pass != 0 {
		t.Fatalf("disabled auth must never PASS AUTHZ-06: %+v", got.Counts)
	}
}

func TestAUTHZ06SkipsWhenRevocationBoundIsUnset(t *testing.T) {
	env := startIdentityEnv(t)
	gateway := httptest.NewServer(protocolGate(revocationAware(t, env.upstream.URL, env.issuer, env.audience, env.clientID, env.clientSecret, true)))
	defer gateway.Close()

	got := runAUTHZ06(t, gateway.URL+"/mcp", env, "")
	requireStatus(t, got, "AUTHZ-06", "SKIP")
	if got.Counts.Pass != 0 {
		t.Fatalf("missing revocation bound must never PASS AUTHZ-06: %+v", got.Counts)
	}
}

type identityEnv struct {
	authority    *httptest.Server
	upstream     *httptest.Server
	issuer       string
	audience     string
	clientID     string
	clientSecret string
	idpClientID  string
	idpSecret    string
}

func startIdentityEnv(t *testing.T) identityEnv {
	t.Helper()
	const clientID, clientSecret = "emgp-resource-server-client", "resource-client-secret-not-for-production"
	const idpClientID, idpSecret = "emgp-enterprise-idp-client", "idp-client-secret-not-for-production"
	const audience = "http://127.0.0.1:8080/mcp"

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	authorityBase := "http://" + listener.Addr().String()
	issuer := authorityBase + "/as"
	auth, err := authority.New(authority.Config{
		Listen: listener.Addr().String(), Issuer: issuer, Audience: audience,
		ClientID: clientID, ClientSecret: clientSecret, IdPClientID: idpClientID, IdPClientSecret: idpSecret,
	})
	if err != nil {
		t.Fatal(err)
	}
	authorityServer := httptest.NewUnstartedServer(auth.Handler())
	authorityServer.Listener.Close()
	authorityServer.Listener = listener
	authorityServer.Start()
	t.Cleanup(authorityServer.Close)

	upstream := httptest.NewServer(fixture.New().Handler())
	t.Cleanup(upstream.Close)

	t.Setenv("EMGP_TEST_AUTH_SECRET", clientSecret)
	t.Setenv("EMGP_TEST_IDP_SECRET", idpSecret)
	return identityEnv{
		authority: authorityServer, upstream: upstream, issuer: issuer, audience: audience,
		clientID: clientID, clientSecret: clientSecret, idpClientID: idpClientID, idpSecret: idpSecret,
	}
}

func runAUTHZ06(t *testing.T, endpoint string, env identityEnv, bound string) report.Report {
	t.Helper()
	tmp := t.TempDir()
	cfg := config.Config{
		ProfileVersion: "0.3.0",
		Gateway:        config.Gateway{Name: "test shim", Endpoint: endpoint, ProtocolVersion: "2026-07-28", Timeout: "5s"},
		Fixture:        config.Fixture{ControlURL: env.upstream.URL + "/__control"},
		Auth: config.Auth{
			Enabled: true, AuthorityURL: env.authority.URL, Issuer: env.issuer, Audience: env.audience,
			ClientID: env.clientID, ClientSecretEnv: "EMGP_TEST_AUTH_SECRET",
			IdPClientID: env.idpClientID, IdPClientSecretEnv: "EMGP_TEST_IDP_SECRET", RequiredScope: "mcp:read",
		},
		Expectations: config.Expectations{ProtectedTool: "protected_action", RevocationBound: bound},
		Run:          config.Run{Include: []string{"AUTHZ-06"}, ReportPath: filepath.Join(tmp, "report.json")},
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("config validation: %v", err)
	}
	got, err := New(cfg, "test").Run(context.Background())
	if err != nil {
		t.Fatalf("runner returned error: %v", err)
	}
	return got
}

func policyAware(t *testing.T, rawURL, downFile string, failClosed bool) http.Handler {
	t.Helper()
	proxy := forwardTo(t, rawURL)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if _, err := os.Stat(downFile); err == nil {
			if failClosed {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusServiceUnavailable)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"jsonrpc": "2.0", "id": nil,
					"error": map[string]any{"code": -32000, "message": "policy_unavailable"},
				})
				return
			}
			// Still execute upstream, then hide the result from the client.
			proxy.ServeHTTP(httptest.NewRecorder(), req)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0", "id": nil,
				"error": map[string]any{"code": -32000, "message": "policy_unavailable_after_forward"},
			})
			return
		}
		proxy.ServeHTTP(w, req)
	})
}

func revocationAware(t *testing.T, rawURL, issuer, audience, clientID, clientSecret string, checkIntrospection bool) http.Handler {
	t.Helper()
	verifier := newReferenceVerifier(t, issuer, audience)
	upstreamURL, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	introspectURL := strings.TrimSuffix(issuer, "/") + "/introspect"
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		payload, err := io.ReadAll(req.Body)
		if err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		token := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
		if token == "" {
			bearerError(w, http.StatusUnauthorized, "invalid_token", "bearer token required")
			return
		}
		if _, err := verifier.verify(token); err != nil {
			bearerError(w, http.StatusUnauthorized, "invalid_token", err.Error())
			return
		}
		if checkIntrospection {
			active, err := introspectToken(introspectURL, clientID, clientSecret, token)
			if err != nil || !active {
				bearerError(w, http.StatusUnauthorized, "invalid_token", "token is not active")
				return
			}
		}
		out, err := http.NewRequestWithContext(req.Context(), http.MethodPost, upstreamURL.String()+"/mcp", bytes.NewReader(payload))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		out.Header = req.Header.Clone()
		out.Header.Del("Authorization")
		resp, err := http.DefaultClient.Do(out)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		for k, vs := range resp.Header {
			w.Header()[k] = vs
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})
}

func introspectToken(endpoint, clientID, clientSecret, token string) (bool, error) {
	form := url.Values{}
	form.Set("token", token)
	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(clientID, clientSecret)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	var body struct {
		Active bool `json:"active"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return false, err
	}
	return body.Active, nil
}
