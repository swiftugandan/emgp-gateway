package jwks

import (
	"context"
	"crypto"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/config"
)

const maxJWKSBytes = 1 << 20

// Cache holds per-issuer JWKS sets fetched from configured URLs only.
type Cache struct {
	mu      sync.Mutex
	urls    map[string]string
	sets    map[string]*Set
	last    map[string]time.Time
	fetched map[string]bool
	min     time.Duration
	client  *http.Client
	now     func() time.Time
}

// NewCache indexes authorization-server JWKS URLs from config.
func NewCache(servers []config.AuthorizationServer, minRefresh time.Duration) *Cache {
	urls := make(map[string]string, len(servers))
	for _, s := range servers {
		if s.Issuer == "" || s.JWKSURI == "" {
			continue
		}
		urls[s.Issuer] = s.JWKSURI
	}
	if minRefresh < 0 {
		minRefresh = 0
	}
	return &Cache{
		urls:    urls,
		sets:    make(map[string]*Set),
		last:    make(map[string]time.Time),
		fetched: make(map[string]bool),
		min:     minRefresh,
		client:  defaultClient(),
		now:     time.Now,
	}
}

// WithClient replaces the HTTP client (tests).
func (c *Cache) WithClient(cl *http.Client) *Cache {
	if cl != nil {
		c.client = cl
	}
	return c
}

// WithNow replaces the clock (tests).
func (c *Cache) WithNow(now func() time.Time) *Cache {
	if now != nil {
		c.now = now
	}
	return c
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
			return fail(KindRedirect, "jwks: redirects are not followed")
		},
	}
}

// Lookup returns the key for (issuer, kid).
// An unknown kid triggers one fetch when the last fetch is older than min refresh.
// It never tries a different kid.
func (c *Cache) Lookup(ctx context.Context, issuer, kid string) (crypto.PublicKey, error) {
	if c == nil {
		return nil, fail(KindUnknownIssuer, "jwks: no cache")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.urls[issuer]; !ok {
		return nil, fail(KindUnknownIssuer, "jwks: issuer is not configured")
	}
	if k, ok := c.keyLocked(issuer, kid); ok {
		return k, nil
	}
	if err := c.maybeRefreshLocked(ctx, issuer); err != nil {
		if k, ok := c.keyLocked(issuer, kid); ok {
			return k, nil
		}
		return nil, err
	}
	if k, ok := c.keyLocked(issuer, kid); ok {
		return k, nil
	}
	return nil, fail(KindUnknownKey, "jwks: signing key is unknown")
}

// Warm fetches every configured JWKS URL.
func (c *Cache) Warm(ctx context.Context) error {
	if c == nil {
		return fail(KindUnknownIssuer, "jwks: no cache")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var first error
	for issuer := range c.urls {
		if err := c.fetchLocked(ctx, issuer); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// Fetched reports whether issuer's JWKS has been retrieved at least once.
func (c *Cache) Fetched(issuer string) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fetched[issuer]
}

func (c *Cache) keyLocked(issuer, kid string) (crypto.PublicKey, bool) {
	set := c.sets[issuer]
	if set == nil {
		return nil, false
	}
	return set.Key(kid)
}

func (c *Cache) maybeRefreshLocked(ctx context.Context, issuer string) error {
	now := c.now()
	if last, ok := c.last[issuer]; ok && c.min > 0 && now.Sub(last) < c.min {
		return fail(KindUnknownKey, "jwks: signing key is unknown")
	}
	return c.fetchLocked(ctx, issuer)
}

func (c *Cache) fetchLocked(ctx context.Context, issuer string) error {
	uri := c.urls[issuer]
	if err := checkJWKSURL(uri); err != nil {
		c.last[issuer] = c.now()
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, uri, nil)
	if err != nil {
		c.last[issuer] = c.now()
		return fail(KindFetch, "jwks: fetch failed")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		c.last[issuer] = c.now()
		if e, ok := AsError(err); ok {
			return e
		}
		return fail(KindFetch, "jwks: fetch failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		c.last[issuer] = c.now()
		return fail(KindFetch, "jwks: fetch failed")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxJWKSBytes+1))
	if err != nil {
		c.last[issuer] = c.now()
		return fail(KindFetch, "jwks: fetch failed")
	}
	if len(body) > maxJWKSBytes {
		c.last[issuer] = c.now()
		return fail(KindTooLarge, "jwks: document exceeds 1 MiB")
	}
	set, err := Parse(body)
	c.last[issuer] = c.now()
	if err != nil {
		return err
	}
	c.sets[issuer] = set
	c.fetched[issuer] = true
	return nil
}

func checkJWKSURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil || u.Fragment != "" {
		return fail(KindURL, "jwks: URL is not allowed")
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if isLoopback(u.Hostname()) {
			return nil
		}
		return fail(KindURL, "jwks: HTTP is allowed only for loopback")
	default:
		return fail(KindURL, "jwks: URL is not allowed")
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
