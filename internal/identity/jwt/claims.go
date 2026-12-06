package jwt

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/swiftugandan/emgp-gateway/internal/identity"
)

// Check is the semantic constraint set applied after signature verification.
type Check struct {
	Issuers  []string
	Audience string
	Skew     time.Duration
	Now      time.Time
}

// Principal maps verified claims onto identity.Principal.
func (v *Verified) Principal(check Check) (*identity.Principal, error) {
	if v == nil {
		return nil, fail(KindUnverified, "jwt: token is not verified")
	}
	var raw map[string]any
	if err := decodeUnique(v.payload, &raw); err != nil {
		return nil, err
	}
	now := check.Now
	if now.IsZero() {
		now = time.Now()
	}
	skew := check.Skew
	if skew < 0 {
		skew = 0
	}

	iss, ok := raw["iss"].(string)
	if !ok || iss == "" || !issuerTrusted(iss, check.Issuers) {
		return nil, fail(KindIssuer, "jwt: issuer is not trusted")
	}
	sub, ok := raw["sub"].(string)
	if !ok || sub == "" {
		return nil, fail(KindSubject, "jwt: subject is missing")
	}
	auds, ok := audienceValues(raw["aud"])
	if !ok || !containsExact(auds, check.Audience) {
		return nil, fail(KindAudience, "jwt: audience does not include this resource")
	}

	exp, ok := asUnix(raw["exp"])
	if !ok {
		return nil, fail(KindExpired, "jwt: exp is missing")
	}
	if now.Unix() >= exp+int64(skew.Seconds()) {
		return nil, fail(KindExpired, "jwt: token is expired")
	}

	if _, present := raw["nbf"]; present {
		nbf, ok := asUnix(raw["nbf"])
		if !ok {
			return nil, fail(KindNotYetValid, "jwt: nbf is invalid")
		}
		if now.Unix()+int64(skew.Seconds()) < nbf {
			return nil, fail(KindNotYetValid, "jwt: token is not yet valid")
		}
	}

	iat, ok := asUnix(raw["iat"])
	if !ok {
		return nil, fail(KindIssuedAt, "jwt: iat is missing")
	}
	if iat > now.Unix()+int64(skew.Seconds()) {
		return nil, fail(KindIssuedAt, "jwt: iat is in the future")
	}

	p := &identity.Principal{
		Issuer:      iss,
		Subject:     sub,
		ClientID:    asOptionalString(raw["client_id"]),
		Type:        principalType(raw["principal_type"]),
		Scopes:      splitScopes(raw["scope"]),
		Audience:    auds,
		AuthnMethod: asOptionalString(raw["authn_method"]),
		TokenID:     asOptionalString(raw["jti"]),
		IssuedAt:    time.Unix(iat, 0).UTC(),
		ExpiresAt:   time.Unix(exp, 0).UTC(),
		Tenant:      asOptionalString(raw["tenant"]),
	}
	if p.Type == "" {
		return nil, fail(KindMalformed, "jwt: principal_type is invalid")
	}
	p.NormalizeScopes()
	return p, nil
}

func issuerTrusted(iss string, issuers []string) bool {
	for _, t := range issuers {
		if t == iss {
			return true
		}
	}
	return false
}

func containsExact(values []string, want string) bool {
	if want == "" {
		return false
	}
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

func audienceValues(v any) ([]string, bool) {
	switch t := v.(type) {
	case string:
		if t == "" {
			return nil, false
		}
		return []string{t}, true
	case []any:
		if len(t) == 0 {
			return nil, false
		}
		out := make([]string, 0, len(t))
		for _, item := range t {
			s, ok := item.(string)
			if !ok || s == "" {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	default:
		return nil, false
	}
}

func asUnix(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	return i, err == nil
}

func asOptionalString(v any) string {
	s, _ := v.(string)
	return s
}

func principalType(v any) identity.PrincipalType {
	if v == nil {
		return identity.PrincipalUser
	}
	s, ok := v.(string)
	if !ok {
		return ""
	}
	switch s {
	case string(identity.PrincipalUser):
		return identity.PrincipalUser
	case string(identity.PrincipalClient):
		return identity.PrincipalClient
	case "":
		return identity.PrincipalUser
	default:
		return ""
	}
}

func splitScopes(v any) []string {
	s, ok := v.(string)
	if !ok || s == "" {
		return nil
	}
	return strings.Fields(s)
}
