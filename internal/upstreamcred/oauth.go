package upstreamcred

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
)

const (
	oauthSkew       = 30 * time.Second
	maxTokenBytes   = 1 << 20
	defaultTokenTTL = time.Minute
)

type oauthSource struct {
	tokenURL   string
	clientID   string
	secretEnv  string
	secretFile string
	resource   string
	header     string
	prefix     string
	client     *http.Client
	now        func() time.Time

	mu      sync.Mutex
	token   string
	expires time.Time
}

func newOAuth(cred config.Credential) (*oauthSource, error) {
	if cred.TokenURL == "" || cred.ClientID == "" {
		return nil, fmt.Errorf("upstreamcred: oauth_client_credentials needs token_url and client_id")
	}
	if cred.ClientSecretEnv == "" && cred.ClientSecretFile == "" {
		return nil, fmt.Errorf("upstreamcred: oauth_client_credentials needs client_secret_env or client_secret_file")
	}
	if err := checkTokenURL(cred.TokenURL); err != nil {
		return nil, err
	}
	header := cred.Header
	if header == "" {
		header = "Authorization"
	}
	prefix := cred.Prefix
	if prefix == "" {
		prefix = "Bearer "
	}
	return &oauthSource{
		tokenURL:   cred.TokenURL,
		clientID:   cred.ClientID,
		secretEnv:  cred.ClientSecretEnv,
		secretFile: cred.ClientSecretFile,
		resource:   cred.Resource,
		header:     header,
		prefix:     prefix,
		client:     oauthClient(),
		now:        time.Now,
	}, nil
}

func (s *oauthSource) Name() string { return "oauth_client_credentials" }

func (s *oauthSource) Apply(ctx context.Context, out *http.Request, _ *identity.Principal) error {
	if out == nil {
		return fmt.Errorf("upstreamcred: nil request")
	}
	tok, err := s.tokenValue(ctx)
	if err != nil {
		return err
	}
	out.Header.Set(s.header, s.prefix+tok)
	return nil
}

func (s *oauthSource) tokenValue(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if s.token != "" && now.Add(oauthSkew).Before(s.expires) {
		return s.token, nil
	}
	tok, exp, err := s.fetch(ctx)
	if err != nil {
		return "", err
	}
	s.token = tok
	s.expires = exp
	return tok, nil
}

func (s *oauthSource) fetch(ctx context.Context) (string, time.Time, error) {
	secret, err := secretValue(s.secretEnv, s.secretFile)
	if err != nil {
		return "", time.Time{}, err
	}
	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	if s.resource != "" {
		form.Set("resource", s.resource)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", time.Time{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Basic "+basicAuth(s.clientID, secret))
	resp, err := s.client.Do(req)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("upstreamcred: token request failed")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTokenBytes+1))
	if err != nil {
		return "", time.Time{}, fmt.Errorf("upstreamcred: token request failed")
	}
	if len(body) > maxTokenBytes {
		return "", time.Time{}, fmt.Errorf("upstreamcred: token response is too large")
	}
	if resp.StatusCode != http.StatusOK {
		return "", time.Time{}, fmt.Errorf("upstreamcred: token endpoint returned HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || parsed.AccessToken == "" {
		return "", time.Time{}, fmt.Errorf("upstreamcred: token response is invalid")
	}
	ttl := time.Duration(parsed.ExpiresIn) * time.Second
	if ttl <= 0 {
		ttl = defaultTokenTTL
	}
	return parsed.AccessToken, s.now().Add(ttl), nil
}

func basicAuth(id, secret string) string {
	return base64.StdEncoding.EncodeToString([]byte(url.QueryEscape(id) + ":" + url.QueryEscape(secret)))
}

func oauthClient() *http.Client {
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			Proxy:               nil,
			TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout: 5 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return fmt.Errorf("upstreamcred: redirects are not followed")
		},
	}
}

func checkTokenURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("upstreamcred: token_url is not allowed")
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if isLoopback(u.Hostname()) {
			return nil
		}
		return fmt.Errorf("upstreamcred: HTTP token_url is allowed only for loopback")
	default:
		return fmt.Errorf("upstreamcred: token_url is not allowed")
	}
}

func isLoopback(host string) bool {
	h := strings.TrimSuffix(host, ".")
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}
