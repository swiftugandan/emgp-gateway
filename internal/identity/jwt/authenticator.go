package jwt

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/gwerr"
	"github.com/swiftugandan/emgp-gateway/internal/identity"
	"github.com/swiftugandan/emgp-gateway/internal/identity/introspection"
	"github.com/swiftugandan/emgp-gateway/internal/identity/jwks"
)

type authenticator struct {
	algs    []string
	typ     string
	skew    time.Duration
	issuers []string
	cache   *jwks.Cache
	intro   introspection.Checker
}

type denyAll struct{}

func (denyAll) Active(context.Context, string) (bool, error) {
	return false, nil
}

// NewAuthenticator returns a JWT resource-server authenticator.
// Mode "none" is a pass-through that leaves the caller anonymous.
func NewAuthenticator(cfg config.Auth) identity.Authenticator {
	if strings.EqualFold(cfg.Mode, "none") {
		return nopAuthenticator{}
	}
	issuers := make([]string, 0, len(cfg.AuthorizationServers))
	for _, s := range cfg.AuthorizationServers {
		if s.Issuer != "" {
			issuers = append(issuers, s.Issuer)
		}
	}
	cache := jwks.NewCache(cfg.AuthorizationServers, cfg.JWKSMinRefresh.Duration())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = cache.Warm(ctx)
	algs := append([]string(nil), cfg.AcceptedAlgs...)
	if len(algs) == 0 {
		algs = []string{"RS256", "ES256"}
	}
	typ := cfg.RequireTyp
	if typ == "" {
		typ = "at+jwt"
	}
	return &authenticator{
		algs:    algs,
		typ:     typ,
		skew:    cfg.ClockSkew.Duration(),
		issuers: issuers,
		cache:   cache,
		intro:   newIntrospection(cfg.Revocation),
	}
}

func newIntrospection(cfg config.Revocation) introspection.Checker {
	if strings.TrimSpace(cfg.IntrospectionURL) == "" {
		return nil
	}
	c, err := introspection.New(cfg)
	if err != nil || c == nil {
		return denyAll{}
	}
	return c
}

func (a *authenticator) Authenticate(ctx context.Context, r *http.Request, route *config.Route) (*identity.Principal, error) {
	meta := metadataURL(route)
	if r == nil {
		return nil, gwerr.MissingToken(meta)
	}
	token, present, err := bearerFrom(r.Header)
	if err != nil {
		return nil, gwerr.InvalidToken("authorization header is not a bearer token", meta)
	}
	if !present || token == "" {
		return nil, gwerr.MissingToken(meta)
	}
	parsed, err := Parse(token)
	if err != nil {
		return nil, gwerr.InvalidToken(invalidDescription(err), meta)
	}
	if parsed.Header.Kid == "" {
		return nil, gwerr.InvalidToken("token signing key is unknown", meta)
	}
	iss := parsed.UnverifiedIssuer()
	if !trustedIssuer(iss, a.issuers) {
		return nil, gwerr.InvalidToken("token issuer is not trusted", meta)
	}
	key, err := a.cache.Lookup(ctx, iss, parsed.Header.Kid)
	if err != nil {
		return nil, gwerr.InvalidToken("token signing key is unknown", meta)
	}
	verified, err := parsed.Verify(key, a.algs, a.typ)
	if err != nil {
		return nil, gwerr.InvalidToken(invalidDescription(err), meta)
	}
	aud := ""
	if route != nil {
		aud = route.Resource
	}
	p, err := verified.Principal(Check{
		Issuers:  a.issuers,
		Audience: aud,
		Skew:     a.skew,
	})
	if err != nil {
		return nil, gwerr.InvalidToken(invalidDescription(err), meta)
	}
	if a.intro != nil {
		active, introErr := a.intro.Active(ctx, token)
		if introErr != nil || !active {
			return nil, gwerr.InvalidToken("token is not active", meta)
		}
	}
	return p, nil
}

func bearerFrom(h http.Header) (string, bool, error) {
	vals := h.Values("Authorization")
	if len(vals) == 0 {
		return "", false, nil
	}
	if len(vals) > 1 {
		return "", true, errHeader
	}
	s := strings.TrimSpace(vals[0])
	if s == "" {
		return "", false, nil
	}
	const prefix = "bearer "
	if strings.EqualFold(s, "bearer") {
		return "", false, nil
	}
	if len(s) < len(prefix) || !strings.EqualFold(s[:len(prefix)], prefix) {
		return "", true, errHeader
	}
	tok := strings.TrimSpace(s[len(prefix):])
	if tok == "" {
		return "", false, nil
	}
	if strings.ContainsAny(tok, " \t") {
		return "", true, errHeader
	}
	return tok, true, nil
}

var errHeader = gwerr.InvalidToken("authorization header is not a bearer token", "")

func trustedIssuer(iss string, issuers []string) bool {
	if iss == "" {
		return false
	}
	for _, t := range issuers {
		if t == iss {
			return true
		}
	}
	return false
}

func invalidDescription(err error) string {
	e, ok := AsError(err)
	if !ok {
		return "token is invalid"
	}
	switch e.Kind {
	case KindExpired:
		return "token is expired"
	case KindIssuer:
		return "token issuer is not trusted"
	case KindAudience:
		return "token audience does not include this resource"
	case KindTyp:
		return "token is not an access token"
	case KindAlg, KindSignature:
		return "token signature is invalid"
	case KindCrit:
		return "token is invalid"
	case KindOversized, KindMalformed, KindDuplicate:
		return "token is malformed"
	case KindNotYetValid:
		return "token is not yet valid"
	case KindIssuedAt, KindSubject:
		return "token is invalid"
	default:
		return "token is invalid"
	}
}

func metadataURL(route *config.Route) string {
	if route == nil || route.Resource == "" {
		return ""
	}
	u, err := url.Parse(route.Resource)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	path := u.EscapedPath()
	u.RawQuery = ""
	u.Fragment = ""
	u.RawPath = ""
	u.Path = "/.well-known/oauth-protected-resource" + path
	return u.String()
}
