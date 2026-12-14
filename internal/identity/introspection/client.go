package introspection

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/config"
)

const (
	maxIntrospectBytes = 64 << 10
	maxCacheEntries    = 1024
	inactiveCacheTTL   = 5 * time.Minute
)

// Checker reports whether a presented access token is still active.
type Checker interface {
	Active(ctx context.Context, token string) (bool, error)
}

type cacheEntry struct {
	active bool
	until  time.Time
}

// Client is an RFC 7662 introspection client. Positive results are cached for
// at most auth.revocation.bound; inactive results are cached longer. Fetch
// errors are never cached and fail closed.
type Client struct {
	endpoint    string
	clientID    string
	secretEnv   string
	secretFile  string
	bound       time.Duration
	inactiveTTL time.Duration
	client      *http.Client
	now         func() time.Time

	mu    sync.Mutex
	cache map[string]cacheEntry
}

// New returns an introspection client for cfg. An empty introspection_url
// disables the client (nil, nil). Misconfiguration is an error.
func New(cfg config.Revocation) (*Client, error) {
	endpoint := strings.TrimSpace(cfg.IntrospectionURL)
	if endpoint == "" {
		return nil, nil
	}
	if err := checkURL(endpoint); err != nil {
		return nil, err
	}
	if cfg.Bound < 0 {
		return nil, fail(KindConfig, "introspection: bound must not be negative")
	}
	if strings.TrimSpace(cfg.ClientID) == "" {
		return nil, fail(KindConfig, "introspection: client_id is required")
	}
	if cfg.ClientSecretEnv == "" && cfg.ClientSecretFile == "" {
		return nil, fail(KindConfig, "introspection: client_secret_env or client_secret_file is required")
	}
	inactive := inactiveCacheTTL
	if d := cfg.Bound.Duration(); d > inactive {
		inactive = d
	}
	return &Client{
		endpoint:    endpoint,
		clientID:    cfg.ClientID,
		secretEnv:   cfg.ClientSecretEnv,
		secretFile:  cfg.ClientSecretFile,
		bound:       cfg.Bound.Duration(),
		inactiveTTL: inactive,
		client:      defaultClient(),
		now:         time.Now,
		cache:       make(map[string]cacheEntry),
	}, nil
}

// WithClient replaces the HTTP client (tests).
func (c *Client) WithClient(cl *http.Client) *Client {
	if c != nil && cl != nil {
		c.client = cl
	}
	return c
}

// WithNow replaces the clock (tests).
func (c *Client) WithNow(now func() time.Time) *Client {
	if c != nil && now != nil {
		c.now = now
	}
	return c
}

// Active reports whether token is active at the authorization server.
// Errors and inactive tokens must be treated as a denial by the caller.
func (c *Client) Active(ctx context.Context, token string) (bool, error) {
	if c == nil {
		return false, fail(KindConfig, "introspection: client is not configured")
	}
	if token == "" {
		return false, nil
	}
	key := tokenKey(token)
	now := c.now()
	c.mu.Lock()
	if e, ok := c.cache[key]; ok && now.Before(e.until) {
		active := e.active
		c.mu.Unlock()
		return active, nil
	}
	c.mu.Unlock()

	active, err := c.introspect(ctx, token)
	if err != nil {
		return false, err
	}
	ttl := c.bound
	if !active {
		ttl = c.inactiveTTL
	}
	if ttl > 0 {
		c.mu.Lock()
		c.evictLocked(now)
		c.cache[key] = cacheEntry{active: active, until: now.Add(ttl)}
		c.mu.Unlock()
	}
	return active, nil
}

func (c *Client) introspect(ctx context.Context, token string) (bool, error) {
	secret, err := secretValue(c.secretEnv, c.secretFile)
	if err != nil {
		return false, err
	}
	form := url.Values{}
	form.Set("token", token)
	form.Set("token_type_hint", "access_token")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return false, fail(KindFetch, "introspection: request failed")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(c.clientID, secret)
	resp, err := c.client.Do(req)
	if err != nil {
		if e, ok := AsError(err); ok {
			return false, e
		}
		return false, fail(KindFetch, "introspection: request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fail(KindFetch, "introspection: request failed")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxIntrospectBytes+1))
	if err != nil {
		return false, fail(KindFetch, "introspection: request failed")
	}
	if len(body) > maxIntrospectBytes {
		return false, fail(KindTooLarge, "introspection: response exceeds 64 KiB")
	}
	var parsed struct {
		Active *bool `json:"active"`
	}
	if err := decodeUnique(body, &parsed); err != nil {
		return false, err
	}
	if parsed.Active == nil {
		return false, fail(KindMalformed, "introspection: active is required")
	}
	return *parsed.Active, nil
}

func (c *Client) evictLocked(now time.Time) {
	for k, e := range c.cache {
		if !now.Before(e.until) {
			delete(c.cache, k)
		}
	}
	if len(c.cache) < maxCacheEntries {
		return
	}
	c.cache = make(map[string]cacheEntry)
}

func tokenKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func defaultClient() *http.Client {
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			Proxy:               nil,
			TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout: 5 * time.Second,
			ForceAttemptHTTP2:   true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return fail(KindRedirect, "introspection: redirects are not followed")
		},
	}
}

func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil || u.Fragment != "" {
		return fail(KindURL, "introspection: URL is not allowed")
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if isLoopback(u.Hostname()) {
			return nil
		}
		return fail(KindURL, "introspection: HTTP is allowed only for loopback")
	default:
		return fail(KindURL, "introspection: URL is not allowed")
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
