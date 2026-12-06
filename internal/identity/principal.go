package identity

import (
	"crypto/sha256"
	"encoding/base64"
	"sort"
	"time"
)

type PrincipalType string

const (
	PrincipalUser   PrincipalType = "user"
	PrincipalClient PrincipalType = "client"
)

// Principal is the authenticated caller. Tenant is reserved for EMGP v0.4 and
// is empty in M1.
type Principal struct {
	Issuer      string
	Subject     string
	ClientID    string
	Type        PrincipalType
	Scopes      []string
	Audience    []string
	AuthnMethod string
	TokenID     string
	IssuedAt    time.Time
	ExpiresAt   time.Time
	Tenant      string
}

// Key is a stable, non-reversible binding id:
// base64url(SHA-256(iss \x00 sub \x00 tenant)).
func (p *Principal) Key() string {
	if p == nil {
		return ""
	}
	h := sha256.New()
	h.Write([]byte(p.Issuer))
	h.Write([]byte{0})
	h.Write([]byte(p.Subject))
	h.Write([]byte{0})
	h.Write([]byte(p.Tenant))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

// HasScopes reports whether p includes every required scope.
func (p *Principal) HasScopes(required ...string) bool {
	if p == nil {
		return len(required) == 0
	}
	have := make(map[string]struct{}, len(p.Scopes))
	for _, s := range p.Scopes {
		have[s] = struct{}{}
	}
	for _, s := range required {
		if _, ok := have[s]; !ok {
			return false
		}
	}
	return true
}

// NormalizeScopes sorts and de-duplicates scopes in place.
func (p *Principal) NormalizeScopes() {
	if p == nil || len(p.Scopes) == 0 {
		return
	}
	sort.Strings(p.Scopes)
	out := p.Scopes[:0]
	var prev string
	for i, s := range p.Scopes {
		if s == "" {
			continue
		}
		if i > 0 && s == prev {
			continue
		}
		out = append(out, s)
		prev = s
	}
	p.Scopes = out
}
