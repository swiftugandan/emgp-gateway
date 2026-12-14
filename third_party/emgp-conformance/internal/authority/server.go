// Package authority provides a deliberately non-production OIDC/OAuth authority
// used only by EMGP conformance tests. It models an enterprise IdP and an MCP
// authorization server with separate signing keys and issuer identifiers.
package authority

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	idJagGrantType         = "urn:ietf:params:oauth:grant-type:jwt-bearer"
	tokenExchangeGrantType = "urn:ietf:params:oauth:grant-type:token-exchange"
	idTokenType            = "urn:ietf:params:oauth:token-type:id_token"
	idJagTokenType         = "urn:ietf:params:oauth:token-type:id-jag"
	idJagJWTType           = "oauth-id-jag+jwt"
	accessJWTType          = "at+jwt"
)

type Config struct {
	Listen          string
	Issuer          string // MCP authorization-server issuer, e.g. http://127.0.0.1:8092/as
	Audience        string // Canonical MCP protected-resource URI
	ClientID        string // OAuth client registered with the MCP authorization server
	ClientSecret    string
	IdPClientID     string // OAuth client registered with the enterprise IdP; defaults to ClientID
	IdPClientSecret string
	AdminToken      string
	TLSCert         string
	TLSKey          string
}

type issuedAccessToken struct {
	clientID string
	sub      string
	scope    string
	aud      string
	exp      int64
	jti      string
}

type Server struct {
	cfg          Config
	asKey        *rsa.PrivateKey
	idpKey       *rsa.PrivateKey
	asKID        string
	idpKID       string
	idpIssuer    string
	mu           sync.Mutex
	issued       int
	exchanges    int
	denied       int
	issuedTokens map[string]issuedAccessToken // keyed by SHA-256 of the token; never the raw token
	revoked      map[string]struct{}
}

func New(cfg Config) (*Server, error) {
	if cfg.IdPClientID == "" {
		cfg.IdPClientID = cfg.ClientID
	}
	if cfg.IdPClientSecret == "" {
		cfg.IdPClientSecret = cfg.ClientSecret
	}
	if cfg.Issuer == "" || cfg.Audience == "" || cfg.ClientID == "" || cfg.ClientSecret == "" || cfg.IdPClientID == "" || cfg.IdPClientSecret == "" {
		return nil, errors.New("issuer, audience, MCP client credentials and enterprise IdP client credentials are required")
	}
	issuerURL, err := url.Parse(cfg.Issuer)
	if err != nil || issuerURL.Scheme == "" || issuerURL.Host == "" || (issuerURL.Scheme != "http" && issuerURL.Scheme != "https") || issuerURL.Path != "/as" || issuerURL.User != nil || issuerURL.RawQuery != "" || issuerURL.Fragment != "" {
		return nil, errors.New("issuer must be an absolute HTTP(S) URL with path /as and no query or fragment")
	}
	audienceURL, err := url.Parse(cfg.Audience)
	if err != nil || audienceURL.Scheme == "" || audienceURL.Host == "" || (audienceURL.Scheme != "http" && audienceURL.Scheme != "https") || audienceURL.User != nil || audienceURL.Fragment != "" {
		return nil, errors.New("audience must be an absolute HTTP(S) URL")
	}
	asKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("generate AS key: %w", err)
	}
	idpKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("generate IdP key: %w", err)
	}
	base := strings.TrimSuffix(cfg.Issuer, "/as")
	if base == cfg.Issuer {
		base = strings.TrimSuffix(cfg.Issuer, "/")
	}
	return &Server{cfg: cfg, asKey: asKey, idpKey: idpKey, asKID: keyID(&asKey.PublicKey), idpKID: keyID(&idpKey.PublicKey), idpIssuer: base + "/idp"}, nil
}

func validateListenPolicy(cfg Config) error {
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:8092"
	}
	host, _, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		return fmt.Errorf("invalid listen address: %w", err)
	}
	ip := net.ParseIP(host)
	loopback := host == "localhost" || (ip != nil && ip.IsLoopback())
	if !loopback {
		if cfg.AdminToken == "" {
			return errors.New("refusing non-loopback bind without an admin token")
		}
		if cfg.TLSCert == "" || cfg.TLSKey == "" {
			return errors.New("refusing non-loopback bind without TLS certificate and key")
		}
		if !strings.HasPrefix(cfg.Issuer, "https://") {
			return errors.New("non-loopback authority issuer must use https")
		}
	}
	return nil
}

func (s *Server) Serve(ctx context.Context) error {
	if s.cfg.Listen == "" {
		s.cfg.Listen = "127.0.0.1:8092"
	}
	if err := validateListenPolicy(s.cfg); err != nil {
		return err
	}
	var err error
	server := &http.Server{Addr: s.cfg.Listen, Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()
	if s.cfg.TLSCert != "" && s.cfg.TLSKey != "" {
		err = server.ListenAndServeTLS(s.cfg.TLSCert, s.cfg.TLSKey)
	} else {
		err = server.ListenAndServe()
	}
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/oauth-authorization-server/as", s.asDiscovery)
	mux.HandleFunc("/as/jwks.json", s.asJWKS)
	mux.HandleFunc("/as/token", s.token)
	mux.HandleFunc("/as/revoke", s.revoke)
	mux.HandleFunc("/as/introspect", s.introspect)
	mux.HandleFunc("/.well-known/oauth-authorization-server/idp", s.idpDiscovery)
	mux.HandleFunc("/idp/jwks.json", s.idpJWKS)
	mux.HandleFunc("/idp/token", s.idpToken)
	mux.HandleFunc("/__admin/access-token", s.adminAccessToken)
	mux.HandleFunc("/__admin/id-token", s.adminIDToken)
	mux.HandleFunc("/__admin/id-jag", s.adminIDJAG)
	mux.HandleFunc("/__admin/state", s.adminState)
	return securityHeaders(mux)
}

func (s *Server) asDiscovery(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer": s.cfg.Issuer, "jwks_uri": s.cfg.Issuer + "/jwks.json", "token_endpoint": s.cfg.Issuer + "/token",
		"revocation_endpoint":                           s.cfg.Issuer + "/revoke",
		"introspection_endpoint":                        s.cfg.Issuer + "/introspect",
		"grant_types_supported":                         []string{"client_credentials", idJagGrantType},
		"token_endpoint_auth_methods_supported":         []string{"client_secret_basic"},
		"revocation_endpoint_auth_methods_supported":    []string{"client_secret_basic"},
		"introspection_endpoint_auth_methods_supported": []string{"client_secret_basic"},
		"scopes_supported":                              []string{"mcp:read", "mcp:write", "mcp:admin"},
		"subject_types_supported":                       []string{"public"}, "id_token_signing_alg_values_supported": []string{"RS256"},
	})
}
func (s *Server) idpDiscovery(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer": s.idpIssuer, "jwks_uri": s.idpIssuer + "/jwks.json", "token_endpoint": s.idpIssuer + "/token",
		"grant_types_supported":                 []string{tokenExchangeGrantType},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic"},
		"subject_types_supported":               []string{"public"}, "id_token_signing_alg_values_supported": []string{"RS256"},
	})
}
func (s *Server) asJWKS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET required", 405)
		return
	}
	writeJSON(w, 200, map[string]any{"keys": []any{jwk(&s.asKey.PublicKey, s.asKID)}})
}
func (s *Server) idpJWKS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET required", 405)
		return
	}
	writeJSON(w, 200, map[string]any{"keys": []any{jwk(&s.idpKey.PublicKey, s.idpKID)}})
}

// idpToken models the second leg of Enterprise-Managed Authorization: an
// Identity Token is exchanged for an ID-JAG scoped to one MCP authorization
// server and (for this EMGP fixture) one protected resource.
func (s *Server) idpToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "invalid form body")
		return
	}
	clientID, secret, ok := r.BasicAuth()
	if !ok || clientID != s.cfg.IdPClientID || secret != s.cfg.IdPClientSecret {
		oauthError(w, http.StatusUnauthorized, "invalid_client", "client authentication failed")
		return
	}
	if r.Form.Get("grant_type") != tokenExchangeGrantType || r.Form.Get("requested_token_type") != idJagTokenType {
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type", "ID-JAG token exchange is required")
		return
	}
	audiences := r.Form["audience"]
	if len(audiences) != 1 || audiences[0] == "" {
		oauthError(w, http.StatusBadRequest, "invalid_request", "exactly one audience is required")
		return
	}
	if audiences[0] != s.cfg.Issuer {
		oauthError(w, http.StatusBadRequest, "invalid_target", "audience is not a trusted MCP authorization server")
		return
	}
	resources := r.Form["resource"]
	if len(resources) != 1 || resources[0] == "" || resources[0] != s.cfg.Audience {
		oauthError(w, http.StatusBadRequest, "invalid_target", "exactly one approved MCP resource is required")
		return
	}
	if r.Form.Get("subject_token_type") != idTokenType {
		oauthError(w, http.StatusBadRequest, "invalid_request", "subject_token_type must identify an OpenID Connect ID Token")
		return
	}
	subjectToken := r.Form.Get("subject_token")
	claims, header, err := verifyJWT(subjectToken, &s.idpKey.PublicKey)
	if err != nil || header["kid"] != s.idpKID {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "identity assertion signature or key is invalid")
		return
	}
	if tokenType, ok := header["typ"].(string); ok && tokenType != "JWT" {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "subject token is not an OpenID Connect ID Token")
		return
	}
	if claims["iss"] != s.idpIssuer || !validIDTokenAudience(claims["aud"], claims["azp"], s.cfg.IdPClientID) {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "identity assertion issuer or client audience/authorized-party binding is invalid")
		return
	}
	if subject, _ := claims["sub"].(string); subject == "" {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "identity assertion subject is missing")
		return
	}
	if exp, valid := numericDate(claims["exp"]); !valid || time.Now().Unix() >= exp {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "identity assertion is expired or has no valid expiry")
		return
	}
	if iat, valid := numericDate(claims["iat"]); !valid || iat > time.Now().Unix()+60 {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "identity assertion issued-at claim is invalid")
		return
	}
	scope := r.Form.Get("scope")
	if scope == "" {
		scope = "mcp:read"
	}
	idJagClaims := map[string]any{
		"iss": s.idpIssuer, "sub": claims["sub"], "aud": audiences[0],
		"client_id": s.cfg.ClientID, "resource": resources[0], "scope": scope,
	}
	idJag, err := signJWT(s.idpKey, s.idpKID, idJagJWTType, idJagClaims, 5*time.Minute)
	if err != nil {
		oauthError(w, http.StatusInternalServerError, "server_error", "could not issue ID-JAG")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"issued_token_type": idJagTokenType, "access_token": idJag, "token_type": "N_A", "expires_in": 300,
	})
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		oauthError(w, 400, "invalid_request", "invalid form body")
		return
	}
	if !s.authenticateASClient(w, r) {
		return
	}
	resources := r.Form["resource"]
	if len(resources) != 1 || resources[0] == "" {
		oauthError(w, http.StatusBadRequest, "invalid_target", "exactly one resource is required")
		return
	}
	resource := resources[0]
	if resource != s.cfg.Audience {
		oauthError(w, http.StatusBadRequest, "invalid_target", "resource is not served by this authorization server")
		return
	}
	switch r.Form.Get("grant_type") {
	case "client_credentials":
		scope := r.Form.Get("scope")
		if scope == "" {
			scope = "mcp:read"
		}
		token, err := s.issueAccessToken(map[string]any{"sub": s.cfg.ClientID, "client_id": s.cfg.ClientID, "scope": scope, "aud": resource, "principal_type": "client"}, time.Hour)
		if err != nil {
			oauthError(w, 500, "server_error", "could not issue token")
			return
		}
		writeJSON(w, 200, map[string]any{"access_token": token, "token_type": "Bearer", "expires_in": 3600, "scope": scope})
	case idJagGrantType:
		assertion := r.Form.Get("assertion")
		if assertion == "" {
			assertion = r.Form.Get("client_assertion")
		}
		claims, err := s.verifyIDJAG(assertion, s.cfg.ClientID, resource)
		if err != nil {
			s.mu.Lock()
			s.denied++
			s.mu.Unlock()
			oauthError(w, 400, "invalid_grant", err.Error())
			return
		}
		scope, _ := claims["scope"].(string)
		if scope == "" {
			scope = r.Form.Get("scope")
		}
		accessClaims := map[string]any{"sub": claims["sub"], "client_id": s.cfg.ClientID, "scope": scope, "aud": resource, "principal_type": "user", "authn_method": "enterprise-managed-authorization"}
		if act, ok := claims["act"]; ok {
			accessClaims["act"] = act
		}
		if tenant, ok := claims["tenant"]; ok {
			accessClaims["tenant"] = tenant
		}
		token, err := s.issueAccessToken(accessClaims, time.Hour)
		if err != nil {
			oauthError(w, 500, "server_error", "could not issue token")
			return
		}
		s.mu.Lock()
		s.exchanges++
		s.mu.Unlock()
		writeJSON(w, 200, map[string]any{"access_token": token, "token_type": "Bearer", "expires_in": 3600, "scope": scope})
	default:
		oauthError(w, 400, "unsupported_grant_type", "grant type is not supported")
	}
}

func (s *Server) adminAccessToken(w http.ResponseWriter, r *http.Request) {
	if !s.adminAllowed(w, r) {
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	var input struct {
		Subject       string `json:"subject"`
		Audience      string `json:"audience"`
		Issuer        string `json:"issuer"`
		Scope         string `json:"scope"`
		ClientID      string `json:"client_id"`
		ExpiresIn     int64  `json:"expires_in"`
		KID           string `json:"kid"`
		Tamper        bool   `json:"tamper_signature"`
		PrincipalType string `json:"principal_type"`
	}
	if err := decodeLimited(r.Body, &input); err != nil {
		http.Error(w, "invalid JSON", 400)
		return
	}
	if input.Subject == "" {
		input.Subject = "user:emgp-alice"
	}
	if input.Audience == "" {
		input.Audience = s.cfg.Audience
	}
	if input.Issuer == "" {
		input.Issuer = s.cfg.Issuer
	}
	if input.Scope == "" {
		input.Scope = "mcp:read"
	}
	if input.ClientID == "" {
		input.ClientID = s.cfg.ClientID
	}
	if input.PrincipalType == "" {
		input.PrincipalType = "user"
	}
	if input.ExpiresIn == 0 {
		input.ExpiresIn = 300
	}
	claims := map[string]any{"sub": input.Subject, "aud": input.Audience, "iss": input.Issuer, "scope": input.Scope, "client_id": input.ClientID, "principal_type": input.PrincipalType}
	token, err := s.issueAccessTokenWithOptions(claims, time.Duration(input.ExpiresIn)*time.Second, input.KID, input.Tamper)
	if err != nil {
		http.Error(w, "could not issue test token", 500)
		return
	}
	writeJSON(w, 200, map[string]any{"access_token": token, "token_type": "Bearer", "expires_in": input.ExpiresIn})
}

func (s *Server) adminIDToken(w http.ResponseWriter, r *http.Request) {
	if !s.adminAllowed(w, r) {
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	var input struct {
		Subject            string `json:"subject"`
		Issuer             string `json:"issuer"`
		Audience           string `json:"audience"`
		AdditionalAudience string `json:"additional_audience"`
		AZP                string `json:"azp"`
		ExpiresIn          int64  `json:"expires_in"`
	}
	if err := decodeLimited(r.Body, &input); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	if input.Subject == "" {
		input.Subject = "user:emgp-alice"
	}
	if input.Audience == "" {
		input.Audience = s.cfg.IdPClientID
	}
	if input.ExpiresIn == 0 {
		input.ExpiresIn = 300
	}
	issuer := input.Issuer
	if issuer == "" {
		issuer = s.idpIssuer
	}
	var audience any = input.Audience
	if input.AdditionalAudience != "" {
		audience = []string{input.Audience, input.AdditionalAudience}
	}
	claims := map[string]any{"iss": issuer, "sub": input.Subject, "aud": audience}
	if input.AZP != "" {
		claims["azp"] = input.AZP
	}
	token, err := signJWT(s.idpKey, s.idpKID, "JWT", claims, time.Duration(input.ExpiresIn)*time.Second)
	if err != nil {
		http.Error(w, "could not issue test ID Token", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id_token": token, "issuer": issuer, "audience": audience, "expires_in": input.ExpiresIn})
}

func (s *Server) adminIDJAG(w http.ResponseWriter, r *http.Request) {
	if !s.adminAllowed(w, r) {
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	var input struct {
		Subject       string `json:"subject"`
		ClientID      string `json:"client_id"`
		Audience      string `json:"audience"`
		Resource      string `json:"resource"`
		Scope         string `json:"scope"`
		Tenant        string `json:"tenant"`
		WrongAudience bool   `json:"wrong_audience"`
		WrongClient   bool   `json:"wrong_client"`
		OmitJTI       bool   `json:"omit_jti"`
		OmitIAT       bool   `json:"omit_iat"`
		ExpiresIn     int64  `json:"expires_in"`
	}
	if err := decodeLimited(r.Body, &input); err != nil {
		http.Error(w, "invalid JSON", 400)
		return
	}
	if input.Subject == "" {
		input.Subject = "user:emgp-alice"
	}
	if input.ClientID == "" {
		input.ClientID = s.cfg.ClientID
	}
	if input.Audience == "" {
		input.Audience = s.cfg.Issuer
	}
	if input.WrongAudience {
		input.Audience = s.cfg.Issuer + "/wrong"
	}
	if input.WrongClient {
		input.ClientID = "other-client"
	}
	if input.Resource == "" {
		input.Resource = s.cfg.Audience
	}
	if input.Scope == "" {
		input.Scope = "mcp:read"
	}
	if input.ExpiresIn == 0 {
		input.ExpiresIn = 300
	}
	claims := map[string]any{"iss": s.idpIssuer, "sub": input.Subject, "aud": input.Audience, "client_id": input.ClientID, "resource": input.Resource, "scope": input.Scope}
	if input.OmitJTI {
		claims["jti"] = ""
	}
	if input.OmitIAT {
		claims["iat"] = nil
	}
	if input.Tenant != "" {
		claims["tenant"] = input.Tenant
	}
	token, err := signJWT(s.idpKey, s.idpKID, idJagJWTType, claims, time.Duration(input.ExpiresIn)*time.Second)
	if err != nil {
		http.Error(w, "could not issue ID-JAG", 500)
		return
	}
	writeJSON(w, 200, map[string]any{"id_jag": token, "issuer": s.idpIssuer, "audience": input.Audience, "resource": input.Resource})
}

func (s *Server) verifyIDJAG(token, clientID, resource string) (map[string]any, error) {
	claims, header, err := verifyJWT(token, &s.idpKey.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("ID-JAG signature invalid")
	}
	if header["kid"] != s.idpKID {
		return nil, errors.New("ID-JAG signing key is not trusted")
	}
	if header["typ"] != idJagJWTType {
		return nil, errors.New("ID-JAG typ is invalid")
	}
	if claims["iss"] != s.idpIssuer {
		return nil, errors.New("ID-JAG issuer is not trusted")
	}
	if !audienceContains(claims["aud"], s.cfg.Issuer) {
		return nil, errors.New("ID-JAG audience does not identify this authorization server")
	}
	if claims["client_id"] != clientID {
		return nil, errors.New("ID-JAG client binding does not match authenticated client")
	}
	if !audienceContains(claims["resource"], resource) {
		return nil, errors.New("ID-JAG resource does not match requested resource")
	}
	if sub, _ := claims["sub"].(string); sub == "" {
		return nil, errors.New("ID-JAG subject is missing")
	}
	if jti, _ := claims["jti"].(string); jti == "" {
		return nil, errors.New("ID-JAG jti is missing")
	}
	if exp, ok := numericDate(claims["exp"]); !ok || time.Now().Unix() >= exp {
		return nil, errors.New("ID-JAG is expired or has no valid exp")
	}
	if iat, ok := numericDate(claims["iat"]); !ok || iat > time.Now().Unix()+60 {
		return nil, errors.New("ID-JAG has no valid iat or was issued in the future")
	}
	return claims, nil
}

func (s *Server) issueAccessToken(claims map[string]any, ttl time.Duration) (string, error) {
	return s.issueAccessTokenWithOptions(claims, ttl, "", false)
}
func (s *Server) issueAccessTokenWithOptions(claims map[string]any, ttl time.Duration, kid string, tamper bool) (string, error) {
	if _, ok := claims["iss"]; !ok {
		claims["iss"] = s.cfg.Issuer
	}
	if ttl == 0 {
		ttl = 5 * time.Minute
	}
	signingKID := s.asKID
	if kid != "" {
		signingKID = kid
	}
	token, err := signJWT(s.asKey, signingKID, accessJWTType, claims, ttl)
	if err != nil {
		return "", err
	}
	s.issueCounter()
	if tamper {
		parts := strings.Split(token, ".")
		if len(parts) == 3 && len(parts[2]) > 0 {
			first := byte('A')
			if parts[2][0] == 'A' {
				first = 'B'
			}
			parts[2] = string(first) + parts[2][1:]
			token = strings.Join(parts, ".")
		}
	} else {
		s.rememberAccessToken(token)
	}
	return token, nil
}

func (s *Server) authenticateASClient(w http.ResponseWriter, r *http.Request) bool {
	clientID, secret, ok := r.BasicAuth()
	if !ok || clientID != s.cfg.ClientID || secret != s.cfg.ClientSecret {
		oauthError(w, http.StatusUnauthorized, "invalid_client", "client authentication failed")
		return false
	}
	return true
}

func (s *Server) revoke(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "invalid form body")
		return
	}
	if !s.authenticateASClient(w, r) {
		return
	}
	token := r.Form.Get("token")
	if token == "" {
		oauthError(w, http.StatusBadRequest, "invalid_request", "token is required")
		return
	}
	hash := tokenHash(token)
	s.mu.Lock()
	if s.revoked == nil {
		s.revoked = map[string]struct{}{}
	}
	s.revoked[hash] = struct{}{}
	s.mu.Unlock()
	w.WriteHeader(http.StatusOK)
}

func (s *Server) introspect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "invalid form body")
		return
	}
	if !s.authenticateASClient(w, r) {
		return
	}
	token := r.Form.Get("token")
	hash := tokenHash(token)
	s.mu.Lock()
	_, revoked := s.revoked[hash]
	rec, issued := s.issuedTokens[hash]
	s.mu.Unlock()
	if token == "" || !issued || revoked {
		writeJSON(w, http.StatusOK, map[string]any{"active": false})
		return
	}
	if rec.exp > 0 && time.Now().Unix() >= rec.exp {
		writeJSON(w, http.StatusOK, map[string]any{"active": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"active": true, "token_type": "Bearer", "iss": s.cfg.Issuer,
		"aud": rec.aud, "sub": rec.sub, "client_id": rec.clientID, "scope": rec.scope, "exp": rec.exp, "jti": rec.jti,
	})
}

func (s *Server) rememberAccessToken(token string) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		return
	}
	exp, _ := numericDate(claims["exp"])
	rec := issuedAccessToken{
		clientID: stringClaim(claims["client_id"]),
		sub:      stringClaim(claims["sub"]),
		scope:    stringClaim(claims["scope"]),
		aud:      stringClaim(claims["aud"]),
		exp:      exp,
		jti:      stringClaim(claims["jti"]),
	}
	hash := tokenHash(token)
	s.mu.Lock()
	if s.issuedTokens == nil {
		s.issuedTokens = map[string]issuedAccessToken{}
	}
	s.issuedTokens[hash] = rec
	s.mu.Unlock()
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func stringClaim(value any) string {
	s, _ := value.(string)
	return s
}

func (s *Server) adminState(w http.ResponseWriter, r *http.Request) {
	if !s.adminAllowed(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, 200, map[string]any{"access_tokens_issued": s.issued, "access_tokens_revoked": len(s.revoked), "id_jag_exchanges": s.exchanges, "id_jag_rejections": s.denied, "issuer": s.cfg.Issuer, "idp_issuer": s.idpIssuer, "audience": s.cfg.Audience})
}
func (s *Server) adminAllowed(w http.ResponseWriter, r *http.Request) bool {
	if s.cfg.AdminToken != "" {
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(s.cfg.AdminToken)) != 1 {
			http.Error(w, "admin authorization required", http.StatusUnauthorized)
			return false
		}
		return true
	}
	// The no-token mode is intentionally limited to loopback callers. Serve()
	// additionally prevents a non-loopback listener without an admin token.
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	if err != nil || ip == nil || !ip.IsLoopback() {
		http.Error(w, "admin endpoints are loopback-only without an admin token", http.StatusForbidden)
		return false
	}
	return true
}

func (s *Server) issueCounter() { s.mu.Lock(); s.issued++; s.mu.Unlock() }
func signJWT(key *rsa.PrivateKey, kid, typ string, claims map[string]any, ttl time.Duration) (string, error) {
	now := time.Now().Unix()
	body := make(map[string]any, len(claims)+4)
	for k, v := range claims {
		body[k] = v
	}
	if _, ok := body["iat"]; !ok {
		body["iat"] = now
	}
	if _, ok := body["exp"]; !ok {
		body["exp"] = now + int64(ttl.Seconds())
	}
	if _, ok := body["jti"]; !ok {
		body["jti"] = fmt.Sprintf("emgp-%d", now*1_000_000+time.Now().UnixNano()%1_000_000)
	}
	header := map[string]any{"alg": "RS256", "typ": typ, "kid": kid}
	h, _ := json.Marshal(header)
	p, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	input := b64(h) + "." + b64(p)
	digest := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return input + "." + b64(sig), nil
}
func verifyJWT(token string, key *rsa.PublicKey) (map[string]any, map[string]any, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, nil, errors.New("malformed JWT")
	}
	var header, claims map[string]any
	hb, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, nil, err
	}
	pb, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, nil, err
	}
	if err = json.Unmarshal(hb, &header); err != nil {
		return nil, nil, err
	}
	if err = json.Unmarshal(pb, &claims); err != nil {
		return nil, nil, err
	}
	if header["alg"] != "RS256" {
		return nil, nil, errors.New("unexpected alg")
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, nil, err
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], sig); err != nil {
		return nil, nil, err
	}
	return claims, header, nil
}
func validIDTokenAudience(audience, authorizedParty any, clientID string) bool {
	values, ok := audienceStrings(audience)
	if !ok || len(values) == 0 {
		return false
	}
	containsClient := false
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value == "" {
			return false
		}
		if _, duplicate := seen[value]; duplicate {
			return false
		}
		seen[value] = struct{}{}
		if value == clientID {
			containsClient = true
		}
	}
	if !containsClient {
		return false
	}
	if azp, present := authorizedParty.(string); present {
		return azp == clientID
	}
	// The fixture applies a strict OIDC profile: multiple audiences require
	// an explicit authorized-party claim identifying this client.
	return len(values) == 1 && authorizedParty == nil
}

func audienceStrings(value any) ([]string, bool) {
	switch v := value.(type) {
	case string:
		return []string{v}, v != ""
	case []string:
		return v, len(v) > 0
	case []any:
		values := make([]string, 0, len(v))
		for _, item := range v {
			value, ok := item.(string)
			if !ok || value == "" {
				return nil, false
			}
			values = append(values, value)
		}
		return values, len(values) > 0
	default:
		return nil, false
	}
}

func audienceContains(value any, expected string) bool {
	switch v := value.(type) {
	case string:
		return v == expected
	case []any:
		if len(v) != 1 {
			return false
		}
		return v[0] == expected
	case []string:
		if len(v) != 1 {
			return false
		}
		return v[0] == expected
	}
	return false
}
func numericDate(value any) (int64, bool) {
	switch v := value.(type) {
	case float64:
		return int64(v), true
	case int64:
		return v, true
	case int:
		return int64(v), true
	}
	return 0, false
}
func keyID(key *rsa.PublicKey) string {
	digest := sha256.Sum256(key.N.Bytes())
	return base64.RawURLEncoding.EncodeToString(digest[:8])
}
func jwk(key *rsa.PublicKey, kid string) map[string]any {
	return map[string]any{"kty": "RSA", "use": "sig", "alg": "RS256", "kid": kid, "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes())}
}
func b64(value []byte) string { return base64.RawURLEncoding.EncodeToString(value) }
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func oauthError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": code, "error_description": message})
}
func decodeLimited(body io.Reader, value any) error {
	dec := json.NewDecoder(io.LimitReader(body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(value)
}
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

// Metadata exposes the configured local issuer and resource for documentation/tests.
func (s *Server) Metadata() map[string]string {
	return map[string]string{"issuer": s.cfg.Issuer, "idp_issuer": s.idpIssuer, "audience": s.cfg.Audience}
}
