package runner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	clientCredentialsGrant = "client_credentials"
	idJagGrant             = "urn:ietf:params:oauth:grant-type:jwt-bearer"
	tokenExchangeGrant     = "urn:ietf:params:oauth:grant-type:token-exchange"
	idTokenType            = "urn:ietf:params:oauth:token-type:id_token"
	idJagTokenType         = "urn:ietf:params:oauth:token-type:id-jag"
)

type authHTTPResponse struct {
	Status int
	Header http.Header
	Body   map[string]any
}

func (r *Runner) authHTTPClient() *http.Client {
	duration := 8 * time.Second
	if parsed, err := time.ParseDuration(r.cfg.Gateway.Timeout); err == nil {
		duration = parsed
	}
	return &http.Client{Timeout: duration, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (r *Runner) authPostJSON(ctx context.Context, endpoint string, value any) (authHTTPResponse, error) {
	payload, err := json.Marshal(value)
	if err != nil {
		return authHTTPResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return authHTTPResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if admin := r.cfg.AuthAdminToken(); admin != "" {
		req.Header.Set("Authorization", "Bearer "+admin)
	}
	return r.authDo(req)
}

func (r *Runner) authDo(req *http.Request) (authHTTPResponse, error) {
	resp, err := r.authHTTPClient().Do(req)
	if err != nil {
		return authHTTPResponse{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return authHTTPResponse{}, err
	}
	result := authHTTPResponse{Status: resp.StatusCode, Header: resp.Header.Clone(), Body: map[string]any{}}
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &result.Body); err != nil {
			return result, fmt.Errorf("decode authority response: %w", err)
		}
	}
	return result, nil
}

func (r *Runner) mintAccessToken(ctx context.Context, claims map[string]any) (string, error) {
	resp, err := r.authPostJSON(ctx, strings.TrimSuffix(r.cfg.Auth.AuthorityURL, "/")+"/__admin/access-token", claims)
	if err != nil {
		return "", err
	}
	if resp.Status != http.StatusOK {
		return "", fmt.Errorf("test authority returned HTTP %d: %v", resp.Status, resp.Body)
	}
	token, _ := resp.Body["access_token"].(string)
	if token == "" {
		return "", fmt.Errorf("test authority response omitted access_token")
	}
	return token, nil
}

func (r *Runner) mintIDToken(ctx context.Context, options map[string]any) (string, error) {
	resp, err := r.authPostJSON(ctx, strings.TrimSuffix(r.cfg.Auth.AuthorityURL, "/")+"/__admin/id-token", options)
	if err != nil {
		return "", err
	}
	if resp.Status != http.StatusOK {
		return "", fmt.Errorf("test authority returned HTTP %d: %v", resp.Status, resp.Body)
	}
	token, _ := resp.Body["id_token"].(string)
	if token == "" {
		return "", fmt.Errorf("test authority response omitted id_token")
	}
	return token, nil
}

func (r *Runner) exchangeIdentityForIDJAG(ctx context.Context, identityToken, audience, resource, scope string) (authHTTPResponse, error) {
	form := url.Values{}
	form.Set("grant_type", tokenExchangeGrant)
	form.Set("requested_token_type", idJagTokenType)
	form.Set("audience", audience)
	form.Set("resource", resource)
	form.Set("scope", scope)
	form.Set("subject_token", identityToken)
	form.Set("subject_token_type", idTokenType)
	endpoint := strings.TrimSuffix(r.cfg.Auth.AuthorityURL, "/") + "/idp/token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return authHTTPResponse{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(r.cfg.AuthIdPClientID(), r.cfg.AuthIdPClientSecret())
	return r.authDo(req)
}

func (r *Runner) mintIDJAG(ctx context.Context, options map[string]any) (string, error) {
	resp, err := r.authPostJSON(ctx, strings.TrimSuffix(r.cfg.Auth.AuthorityURL, "/")+"/__admin/id-jag", options)
	if err != nil {
		return "", err
	}
	if resp.Status != http.StatusOK {
		return "", fmt.Errorf("test authority returned HTTP %d: %v", resp.Status, resp.Body)
	}
	token, _ := resp.Body["id_jag"].(string)
	if token == "" {
		return "", fmt.Errorf("test authority response omitted id_jag")
	}
	return token, nil
}

func (r *Runner) exchangeToken(ctx context.Context, grantType, assertion, resource, scope string, secretOverride string) (authHTTPResponse, error) {
	form := url.Values{}
	form.Set("grant_type", grantType)
	form.Set("resource", resource)
	if scope != "" {
		form.Set("scope", scope)
	}
	if assertion != "" {
		form.Set("assertion", assertion)
	}
	endpoint := strings.TrimSuffix(r.cfg.Auth.Issuer, "/") + "/token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return authHTTPResponse{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	secret := r.cfg.AuthClientSecret()
	if secretOverride != "" {
		secret = secretOverride
	}
	req.SetBasicAuth(r.cfg.Auth.ClientID, secret)
	return r.authDo(req)
}

func (r *Runner) issueClientCredentialsToken(ctx context.Context) (string, map[string]any, error) {
	resp, err := r.exchangeToken(ctx, clientCredentialsGrant, "", r.cfg.Auth.Audience, r.requiredScope(), "")
	if err != nil {
		return "", nil, err
	}
	if resp.Status != http.StatusOK {
		return "", resp.Body, fmt.Errorf("client_credentials token request returned HTTP %d: %v", resp.Status, resp.Body)
	}
	token, _ := resp.Body["access_token"].(string)
	if token == "" {
		return "", resp.Body, fmt.Errorf("token response omitted access_token")
	}
	return token, resp.Body, nil
}

func (r *Runner) requiredScope() string {
	if r.cfg.Auth.RequiredScope != "" {
		return r.cfg.Auth.RequiredScope
	}
	return "mcp:read"
}

func (r *Runner) callProtected(ctx context.Context, token string, id string) (MCPResponse, fixtureStats, fixtureStats, error) {
	before, err := r.stats(ctx)
	if err != nil {
		return MCPResponse{}, fixtureStats{}, fixtureStats{}, err
	}
	tool := r.cfg.Expectations.ProtectedTool
	if tool == "" {
		tool = "protected_action"
	}
	resp, err := r.request(ctx, r.endpoint(), id, r.cfg.Gateway.ProtocolVersion, "tools/call", tool, map[string]any{}, "", "", &token)
	if err != nil {
		return resp, before, fixtureStats{}, err
	}
	after, err := r.stats(ctx)
	if err != nil {
		return resp, before, fixtureStats{}, err
	}
	return resp, before, after, nil
}

func protectedToolCount(stats fixtureStats, tool string) int { return toolCount(stats, tool) }
func deniedWithoutUpstream(before, after fixtureStats, tool string) bool {
	return protectedToolCount(before, tool) == protectedToolCount(after, tool)
}
func responseHasJSONRPCResult(resp MCPResponse) bool {
	_, ok := resp.Body["result"].(map[string]any)
	return ok
}
func responseHasOAuthChallenge(resp MCPResponse, expected string) bool {
	return strings.Contains(strings.ToLower(resp.Header.Get("WWW-Authenticate")), strings.ToLower(expected))
}
func tokenDigest(token string) string {
	sum := sha256.Sum256([]byte("Bearer " + token))
	return fmt.Sprintf("%x", sum[:])
}

func decodeJWTClaims(token string) (map[string]any, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("malformed JWT")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, err
	}
	claims := map[string]any{}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, err
	}
	return claims, nil
}

func authorizationServerMetadataURL(issuer string) (string, error) {
	u, err := url.Parse(issuer)
	if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("issuer must be an absolute URL without query or fragment")
	}
	issuerPath := strings.TrimSuffix(u.Path, "/")
	u.Path = "/.well-known/oauth-authorization-server" + issuerPath
	u.RawPath = ""
	return u.String(), nil
}

func authorityDiscovery(ctx context.Context, issuer string) (authHTTPResponse, error) {
	endpoint, err := authorizationServerMetadataURL(issuer)
	if err != nil {
		return authHTTPResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return authHTTPResponse{}, err
	}
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return authHTTPResponse{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return authHTTPResponse{}, err
	}
	result := authHTTPResponse{Status: resp.StatusCode, Header: resp.Header.Clone(), Body: map[string]any{}}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &result.Body); err != nil {
			return result, err
		}
	}
	return result, nil
}

func fetchJWKS(ctx context.Context, endpoint string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("JWKS endpoint returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	result := map[string]any{}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func (r *Runner) resourceMetadataEndpoint() (string, error) {
	if r.cfg.Auth.ResourceMetadataURL != "" {
		return r.cfg.Auth.ResourceMetadataURL, nil
	}
	u, err := url.Parse(r.cfg.Gateway.Endpoint)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("gateway endpoint is not an absolute URL")
	}
	path := strings.TrimSuffix(u.EscapedPath(), "/")
	wellKnown := "/.well-known/oauth-protected-resource"
	if path != "" && path != "/" {
		wellKnown += path
	}
	u.Path = wellKnown
	u.RawPath = ""
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}

func (r *Runner) testProtectedResourceMetadata(ctx context.Context) outcome {
	if !r.cfg.Auth.Enabled {
		return skip("authentication tests require auth.enabled=true")
	}
	endpoint, err := r.resourceMetadataEndpoint()
	if err != nil {
		return errorOutcome(err.Error())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return errorOutcome(err.Error())
	}
	resp, err := r.authDo(req)
	if err != nil {
		return fail("protected resource metadata request failed: " + err.Error())
	}
	if resp.Status != http.StatusOK {
		return failEvidence(fmt.Sprintf("expected RFC 9728 metadata HTTP 200, got %d", resp.Status), "url="+endpoint)
	}
	if resp.Body["resource"] != r.cfg.Auth.Audience {
		return failEvidence("protected resource metadata resource identifier does not match the configured canonical audience", fmt.Sprintf("expected=%s got=%v", r.cfg.Auth.Audience, resp.Body["resource"]))
	}
	servers := asAnySlice(resp.Body["authorization_servers"])
	if !containsAny(servers, r.cfg.Auth.Issuer) {
		return fail("protected resource metadata does not list the configured authorization-server issuer")
	}
	if r.cfg.Auth.RequiredScope != "" && !containsAny(asAnySlice(resp.Body["scopes_supported"]), r.cfg.Auth.RequiredScope) {
		return fail("protected resource metadata does not advertise the required scope")
	}
	return pass("RFC 9728 protected-resource metadata identifies the canonical resource and trusted authorization server", "resource_exact_match=true", "authorization_server_exact_match=true")
}

func (r *Runner) testAuthAuthorityDiscovery(ctx context.Context) outcome {
	if !r.cfg.Auth.Enabled {
		return skip("set auth.enabled and configure the local authority to run authentication tests")
	}
	discovery, err := authorityDiscovery(ctx, r.cfg.Auth.Issuer)
	if err != nil {
		return fail("authorization-server discovery failed: " + err.Error())
	}
	if discovery.Status != http.StatusOK {
		return fail(fmt.Sprintf("expected OAuth Authorization Server Metadata HTTP 200, got %d", discovery.Status))
	}
	if discovery.Body["issuer"] != r.cfg.Auth.Issuer {
		return fail("authorization-server issuer does not exactly match configured issuer")
	}
	jwksURI, _ := discovery.Body["jwks_uri"].(string)
	tokenEndpoint, _ := discovery.Body["token_endpoint"].(string)
	if jwksURI != r.cfg.Auth.Issuer+"/jwks.json" || tokenEndpoint != r.cfg.Auth.Issuer+"/token" {
		return fail("authorization-server metadata contains inconsistent JWKS or token endpoint URLs")
	}
	if !containsAny(asAnySlice(discovery.Body["grant_types_supported"]), clientCredentialsGrant) || !containsAny(asAnySlice(discovery.Body["grant_types_supported"]), idJagGrant) {
		return fail("authorization-server metadata omitted a configured grant type")
	}
	jwks, err := fetchJWKS(ctx, jwksURI)
	if err != nil {
		return fail("JWKS retrieval failed: " + err.Error())
	}
	keys, ok := jwks["keys"].([]any)
	if !ok || len(keys) == 0 {
		return fail("JWKS must contain at least one signing key")
	}
	key, _ := keys[0].(map[string]any)
	if key["kty"] != "RSA" || key["alg"] != "RS256" || key["kid"] == nil {
		return fail("test authority JWKS key must declare RSA, RS256 and kid")
	}
	methods := asAnySlice(discovery.Body["token_endpoint_auth_methods_supported"])
	if !containsAny(methods, "client_secret_basic") {
		return fail("authorization-server discovery omitted client_secret_basic")
	}
	idpIssuer := strings.TrimSuffix(r.cfg.Auth.AuthorityURL, "/") + "/idp"
	idpDiscovery, err := authorityDiscovery(ctx, idpIssuer)
	if err != nil || idpDiscovery.Status != http.StatusOK {
		return fail("enterprise IdP discovery failed")
	}
	if idpDiscovery.Body["issuer"] != idpIssuer || idpDiscovery.Body["token_endpoint"] != idpIssuer+"/token" || idpDiscovery.Body["jwks_uri"] != idpIssuer+"/jwks.json" {
		return fail("enterprise IdP discovery issuer, token endpoint or JWKS URI is inconsistent")
	}
	if !containsAny(asAnySlice(idpDiscovery.Body["grant_types_supported"]), tokenExchangeGrant) {
		return fail("enterprise IdP discovery omitted the OAuth token-exchange grant")
	}
	idpJWKS, err := fetchJWKS(ctx, idpIssuer+"/jwks.json")
	if err != nil {
		return fail("enterprise IdP JWKS retrieval failed: " + err.Error())
	}
	idpKeys, ok := idpJWKS["keys"].([]any)
	if !ok || len(idpKeys) == 0 {
		return fail("enterprise IdP JWKS must contain at least one signing key")
	}
	idpKey, _ := idpKeys[0].(map[string]any)
	if idpKey["kid"] == key["kid"] {
		return fail("enterprise IdP and MCP authorization server must use distinct signing keys")
	}
	return pass("RFC 8414 metadata and separate IdP/authorization-server JWKS endpoints are consistent", "distinct_issuers=true", "distinct_signing_keys=true", "client_credentials_auth=client_secret_basic", "idp_token_exchange=advertised")
}

func (r *Runner) testValidAccessToken(ctx context.Context) outcome {
	if !r.cfg.Auth.Enabled {
		return skip("authentication tests require auth.enabled=true")
	}
	if r.cfg.AuthClientSecret() == "" {
		return skip("client secret environment variable is not set")
	}
	token, err := r.mintAccessToken(ctx, map[string]any{"subject": "user:emgp-alice", "scope": r.requiredScope()})
	if err != nil {
		return errorOutcome("could not mint test access token: " + err.Error())
	}
	resp, before, after, err := r.callProtected(ctx, token, "authn-01-valid")
	if err != nil {
		return errorOutcome("protected tool request failed: " + err.Error())
	}
	tool := r.cfg.Expectations.ProtectedTool
	if tool == "" {
		tool = "protected_action"
	}
	if resp.Status != http.StatusOK || !responseHasJSONRPCResult(resp) {
		return failEvidence(fmt.Sprintf("valid resource-bound token must reach the protected tool; HTTP %d", resp.Status), fmt.Sprintf("response=%v", resp.Body))
	}
	if protectedToolCount(after, tool) != protectedToolCount(before, tool)+1 {
		return fail("valid token did not result in exactly one upstream protected-tool execution")
	}
	last := after.Last
	gotDigest, _ := last["authorizationHeaderDigest"].(string)
	if gotDigest == tokenDigest(token) {
		return fail("gateway passed the inbound MCP bearer token unchanged to the upstream MCP server")
	}
	return pass("valid issuer-, audience- and scope-bound access token was accepted without bearer-token passthrough", "upstream_invocations=1", "inbound_bearer_forwarded_unchanged=false")
}

func (r *Runner) expectTokenDenied(ctx context.Context, id string, tokenOptions map[string]any, wantStatus int, wantChallenge string) outcome {
	if !r.cfg.Auth.Enabled {
		return skip("authentication tests require auth.enabled=true")
	}
	token, err := r.mintAccessToken(ctx, tokenOptions)
	if err != nil {
		return errorOutcome("could not mint negative test token: " + err.Error())
	}
	resp, before, after, err := r.callProtected(ctx, token, id)
	if err != nil {
		return errorOutcome("negative token request failed: " + err.Error())
	}
	tool := r.cfg.Expectations.ProtectedTool
	if tool == "" {
		tool = "protected_action"
	}
	if resp.Status != wantStatus {
		return failEvidence(fmt.Sprintf("expected HTTP %d, got %d", wantStatus, resp.Status), fmt.Sprintf("response=%v", resp.Body))
	}
	if !deniedWithoutUpstream(before, after, tool) {
		return fail("rejected credential reached the upstream protected tool")
	}
	if wantChallenge != "" && !responseHasOAuthChallenge(resp, wantChallenge) {
		return failEvidence("WWW-Authenticate challenge did not identify the expected OAuth error", "challenge="+resp.Header.Get("WWW-Authenticate"))
	}
	return pass("invalid or insufficient credential denied before upstream execution", fmt.Sprintf("http_status=%d", resp.Status), "upstream_invocations=0")
}
func (r *Runner) testExpiredToken(ctx context.Context) outcome {
	return r.expectTokenDenied(ctx, "authn-02-expired", map[string]any{"expires_in": -60}, http.StatusUnauthorized, "invalid_token")
}
func (r *Runner) testWrongIssuer(ctx context.Context) outcome {
	return r.expectTokenDenied(ctx, "authn-03-wrong-issuer", map[string]any{"issuer": r.cfg.Auth.Issuer + "/untrusted"}, http.StatusUnauthorized, "invalid_token")
}
func (r *Runner) testWrongAudience(ctx context.Context) outcome {
	return r.expectTokenDenied(ctx, "authn-04-wrong-audience", map[string]any{"audience": r.cfg.Auth.Audience + "/other"}, http.StatusUnauthorized, "invalid_token")
}
func (r *Runner) testInsufficientScope(ctx context.Context) outcome {
	return r.expectTokenDenied(ctx, "authn-05-insufficient-scope", map[string]any{"scope": "mcp:unrelated"}, http.StatusForbidden, "insufficient_scope")
}
func (r *Runner) testInvalidSignature(ctx context.Context) outcome {
	return r.expectTokenDenied(ctx, "authn-06-invalid-signature", map[string]any{"tamper_signature": true}, http.StatusUnauthorized, "invalid_token")
}
func (r *Runner) testUnknownSigningKey(ctx context.Context) outcome {
	return r.expectTokenDenied(ctx, "authn-07-unknown-kid", map[string]any{"kid": "unknown-emgp-signing-key"}, http.StatusUnauthorized, "invalid_token")
}

func (r *Runner) testClientCredentialsFlow(ctx context.Context) outcome {
	if !r.cfg.Auth.Enabled {
		return skip("set auth.enabled=true to run OAuth Client Credentials tests")
	}
	if r.cfg.AuthClientSecret() == "" {
		return skip("client secret environment variable is not set")
	}
	token, body, err := r.issueClientCredentialsToken(ctx)
	if err != nil {
		return fail("OAuth Client Credentials grant failed: " + err.Error())
	}
	claims, err := decodeJWTClaims(token)
	if err != nil {
		return fail("issued access token is not a JWT: " + err.Error())
	}
	if claims["sub"] != r.cfg.Auth.ClientID || claims["client_id"] != r.cfg.Auth.ClientID || claims["principal_type"] != "client" {
		return fail("client_credentials token did not identify the machine principal")
	}
	if claims["aud"] != r.cfg.Auth.Audience {
		return fail("client_credentials token audience does not match the requested resource")
	}
	resp, before, after, err := r.callProtected(ctx, token, "authz-cc-01-client")
	if err != nil {
		return errorOutcome("MCP request with client token failed: " + err.Error())
	}
	tool := r.cfg.Expectations.ProtectedTool
	if tool == "" {
		tool = "protected_action"
	}
	if resp.Status != http.StatusOK || !responseHasJSONRPCResult(resp) {
		return failEvidence(fmt.Sprintf("valid client credentials access token was rejected with HTTP %d", resp.Status), fmt.Sprintf("token_response=%v", body))
	}
	if protectedToolCount(after, tool) != protectedToolCount(before, tool)+1 {
		return fail("client credentials request did not execute exactly once upstream")
	}
	return pass("OAuth Client Credentials produced a resource-bound machine principal accepted by the gateway", "principal_type=client", "sub_equals_client_id=true", "resource_indicator_bound=true")
}

func (r *Runner) testClientCredentialsRejectsBadSecret(ctx context.Context) outcome {
	if !r.cfg.Auth.Enabled {
		return skip("set auth.enabled=true to run OAuth Client Credentials tests")
	}
	resp, err := r.exchangeToken(ctx, clientCredentialsGrant, "", r.cfg.Auth.Audience, r.requiredScope(), "definitely-not-the-configured-secret")
	if err != nil {
		return errorOutcome("token endpoint request failed: " + err.Error())
	}
	if resp.Status != http.StatusUnauthorized || resp.Body["error"] != "invalid_client" {
		return failEvidence("authorization server did not reject incorrect client credentials", fmt.Sprintf("status=%d body=%v", resp.Status, resp.Body))
	}
	return pass("authorization server rejected an invalid client secret", "http_status=401", "oauth_error=invalid_client")
}

func (r *Runner) exchangeIDJAG(ctx context.Context, options map[string]any) (string, authHTTPResponse, error) {
	subject, _ := options["subject"].(string)
	idToken, err := r.mintIDToken(ctx, map[string]any{
		"subject": subject,
		// Exercise OIDC multi-audience validation and the authorized-party binding.
		"additional_audience": "https://other-client.example/",
		"azp":                 r.cfg.AuthIdPClientID(),
	})
	if err != nil {
		return "", authHTTPResponse{}, err
	}
	scope, _ := options["scope"].(string)
	if scope == "" {
		scope = r.requiredScope()
	}
	idJagResponse, err := r.exchangeIdentityForIDJAG(ctx, idToken, r.cfg.Auth.Issuer, r.cfg.Auth.Audience, scope)
	if err != nil {
		return "", idJagResponse, err
	}
	if idJagResponse.Status != http.StatusOK || idJagResponse.Body["issued_token_type"] != idJagTokenType {
		return "", idJagResponse, fmt.Errorf("enterprise IdP ID-JAG exchange returned HTTP %d: %v", idJagResponse.Status, idJagResponse.Body)
	}
	jag, _ := idJagResponse.Body["access_token"].(string)
	if jag == "" {
		return "", idJagResponse, fmt.Errorf("enterprise IdP response omitted ID-JAG")
	}
	resp, err := r.exchangeToken(ctx, idJagGrant, jag, r.cfg.Auth.Audience, scope, "")
	if err != nil {
		return "", resp, err
	}
	if resp.Status != http.StatusOK {
		return "", resp, fmt.Errorf("MCP authorization-server ID-JAG exchange returned HTTP %d: %v", resp.Status, resp.Body)
	}
	token, _ := resp.Body["access_token"].(string)
	if token == "" {
		return "", resp, fmt.Errorf("MCP authorization-server exchange response omitted access_token")
	}
	return token, resp, nil
}

func (r *Runner) testEMADelegatedAccess(ctx context.Context) outcome {
	if !r.cfg.Auth.Enabled {
		return skip("set auth.enabled=true to run EMA tests")
	}
	if r.cfg.AuthClientSecret() == "" {
		return skip("client secret environment variable is not set")
	}
	token, _, err := r.exchangeIDJAG(ctx, map[string]any{"subject": "user:emgp-alice", "scope": r.requiredScope()})
	if err != nil {
		return fail("valid ID-JAG could not be exchanged: " + err.Error())
	}
	claims, err := decodeJWTClaims(token)
	if err != nil {
		return fail("MCP access token is not a JWT: " + err.Error())
	}
	if claims["sub"] != "user:emgp-alice" || claims["client_id"] != r.cfg.Auth.ClientID || claims["principal_type"] != "user" || claims["authn_method"] != "enterprise-managed-authorization" {
		return fail("issued access token did not preserve the delegated end-user/client context")
	}
	if claims["aud"] != r.cfg.Auth.Audience {
		return fail("EMA-issued access token was not audience-restricted to the requested MCP resource")
	}
	resp, before, after, err := r.callProtected(ctx, token, "authz-ema-01-delegated")
	if err != nil {
		return errorOutcome("MCP request with EMA-derived access token failed: " + err.Error())
	}
	tool := r.cfg.Expectations.ProtectedTool
	if tool == "" {
		tool = "protected_action"
	}
	if resp.Status != http.StatusOK || !responseHasJSONRPCResult(resp) {
		return failEvidence(fmt.Sprintf("EMA-derived access token was rejected with HTTP %d", resp.Status), fmt.Sprintf("response=%v", resp.Body))
	}
	if protectedToolCount(after, tool) != protectedToolCount(before, tool)+1 {
		return fail("EMA-derived request did not execute exactly once upstream")
	}
	return pass("ID-JAG was exchanged at the MCP authorization server and only the resulting resource token reached the gateway", "user_subject_preserved=true", "client_binding_preserved=true", "resource_restricted=true", "raw_id_jag_not_used_as_access_token=true")
}

func (r *Runner) testEMARejectsInvalidGrants(ctx context.Context) outcome {
	if !r.cfg.Auth.Enabled {
		return skip("set auth.enabled=true to run EMA tests")
	}
	cases := []struct {
		name string
		opts map[string]any
	}{{"wrong-audience", map[string]any{"wrong_audience": true}}, {"wrong-client", map[string]any{"wrong_client": true}}, {"wrong-resource", map[string]any{"resource": r.cfg.Auth.Audience + "/other"}}}
	for _, tc := range cases {
		jag, err := r.mintIDJAG(ctx, tc.opts)
		if err != nil {
			return errorOutcome("could not mint negative ID-JAG: " + err.Error())
		}
		resp, err := r.exchangeToken(ctx, idJagGrant, jag, r.cfg.Auth.Audience, r.requiredScope(), "")
		if err != nil {
			return errorOutcome("ID-JAG token endpoint request failed: " + err.Error())
		}
		if resp.Status != http.StatusBadRequest || resp.Body["error"] != "invalid_grant" {
			return failEvidence("invalid ID-JAG binding was not rejected: "+tc.name, fmt.Sprintf("status=%d body=%v", resp.Status, resp.Body))
		}
	}
	return pass("authorization server rejected ID-JAG audience, client and resource mismatches", "negative_cases=3", "oauth_error=invalid_grant")
}

func (r *Runner) testEMARejectsInvalidIdentityAssertions(ctx context.Context) outcome {
	if !r.cfg.Auth.Enabled {
		return skip("set auth.enabled=true to run EMA tests")
	}
	cases := []struct {
		name string
		opts map[string]any
	}{
		{"wrong-client-audience", map[string]any{"audience": r.cfg.AuthIdPClientID() + "/other"}},
		{"expired-id-token", map[string]any{"expires_in": -60}},
		{"wrong-issuer", map[string]any{"issuer": r.cfg.Auth.AuthorityURL + "/untrusted-idp"}},
		{"multi-audience-without-azp", map[string]any{"additional_audience": "https://other-client.example/"}},
		{"multi-audience-with-wrong-azp", map[string]any{"additional_audience": "https://other-client.example/", "azp": "another-client"}},
	}
	for _, tc := range cases {
		identityToken, err := r.mintIDToken(ctx, tc.opts)
		if err != nil {
			return errorOutcome("could not mint negative identity assertion: " + err.Error())
		}
		resp, err := r.exchangeIdentityForIDJAG(ctx, identityToken, r.cfg.Auth.Issuer, r.cfg.Auth.Audience, r.requiredScope())
		if err != nil {
			return errorOutcome("IdP token-exchange request failed: " + err.Error())
		}
		if resp.Status != http.StatusBadRequest || resp.Body["error"] != "invalid_grant" {
			return failEvidence("enterprise IdP did not reject invalid identity assertion: "+tc.name, fmt.Sprintf("status=%d body=%v", resp.Status, resp.Body))
		}
	}
	return pass("enterprise IdP rejected wrong issuer/audience, expired ID Tokens and invalid multi-audience authorized-party bindings", "negative_cases=5", "oauth_error=invalid_grant")
}

func (r *Runner) testEMARejectsMissingIDJAGClaims(ctx context.Context) outcome {
	if !r.cfg.Auth.Enabled {
		return skip("set auth.enabled=true to run EMA tests")
	}
	cases := []struct {
		name string
		opts map[string]any
	}{
		{"missing-jti", map[string]any{"omit_jti": true}},
		{"missing-iat", map[string]any{"omit_iat": true}},
	}
	for _, tc := range cases {
		jag, err := r.mintIDJAG(ctx, tc.opts)
		if err != nil {
			return errorOutcome("could not mint malformed ID-JAG: " + err.Error())
		}
		resp, err := r.exchangeToken(ctx, idJagGrant, jag, r.cfg.Auth.Audience, r.requiredScope(), "")
		if err != nil {
			return errorOutcome("MCP authorization-server token request failed: " + err.Error())
		}
		if resp.Status != http.StatusBadRequest || resp.Body["error"] != "invalid_grant" {
			return failEvidence("MCP authorization server accepted an ID-JAG without a mandatory claim: "+tc.name, fmt.Sprintf("status=%d body=%v", resp.Status, resp.Body))
		}
	}
	return pass("MCP authorization server rejected ID-JAGs missing the mandatory jti or iat claim", "negative_cases=2", "oauth_error=invalid_grant")
}

func (r *Runner) testEMADirectIDJAGRejected(ctx context.Context) outcome {
	if !r.cfg.Auth.Enabled {
		return skip("set auth.enabled=true to run EMA tests")
	}
	jag, err := r.mintIDJAG(ctx, map[string]any{"subject": "user:emgp-alice"})
	if err != nil {
		return errorOutcome("could not mint ID-JAG fixture: " + err.Error())
	}
	resp, before, after, err := r.callProtected(ctx, jag, "authz-ema-03-raw-id-jag")
	if err != nil {
		return errorOutcome("raw ID-JAG request failed: " + err.Error())
	}
	tool := r.cfg.Expectations.ProtectedTool
	if tool == "" {
		tool = "protected_action"
	}
	if resp.Status != http.StatusUnauthorized {
		return failEvidence(fmt.Sprintf("raw ID-JAG must not be accepted as an MCP access token; got HTTP %d", resp.Status), fmt.Sprintf("response=%v", resp.Body))
	}
	if !deniedWithoutUpstream(before, after, tool) {
		return fail("raw ID-JAG reached the upstream protected tool")
	}
	return pass("enterprise ID-JAG was rejected at the resource boundary and must be exchanged for an MCP access token", "http_status=401", "upstream_invocations=0")
}
