package admin

import (
	"regexp"
	"strings"
)

// jwtLike matches a compact JWS so a token in a report string is not returned.
// The pattern matches the audit sink scrub.
var jwtLike = regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}(?:\.[A-Za-z0-9_-]{8,}){2}`)

// bearerLike matches an Authorization-style bearer token left in a string.
var bearerLike = regexp.MustCompile(`(?i)\bbearer\s+\S+`)

func secretKey(k string) bool {
	switch strings.ToLower(k) {
	case "authorization", "access_token", "refresh_token", "id_token", "token",
		"client_secret", "password", "secret", "api_key", "apikey", "private_key":
		return true
	default:
		return false
	}
}

func scrubJSON(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			if secretKey(k) {
				t[k] = ""
				continue
			}
			t[k] = scrubJSON(val)
		}
		return t
	case []any:
		for i := range t {
			t[i] = scrubJSON(t[i])
		}
		return t
	case string:
		return scrubString(t)
	default:
		return v
	}
}

func scrubString(s string) string {
	if s == "" {
		return ""
	}
	s = jwtLike.ReplaceAllString(s, "")
	s = bearerLike.ReplaceAllString(s, "")
	return s
}

func scrubEncoded(b []byte) []byte {
	b = jwtLike.ReplaceAll(b, nil)
	b = bearerLike.ReplaceAll(b, nil)
	return b
}
